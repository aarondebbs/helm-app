// Command mkwinres writes the Windows resources (application manifest and version
// information) of the agent, and the icon and version information of Helm Viewer, as COFF .syso objects that "go build" links automatically.
// Binaries that carry a proper manifest and version block are treated far less
// suspiciously by antivirus heuristics than anonymous executables.
//
//	go run ./tools/mkwinres -version 0.4.0 -out cmd/helm-agent
//
// build.sh passes the other flags for Helm Viewer.
package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf16"
)

const manifestXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
  <assemblyIdentity type="win32" name="Helm.Agent" version="%s" processorArchitecture="*"/>
  <description>Helm management agent</description>
  <trustInfo xmlns="urn:schemas-microsoft-com:asm.v3">
    <security><requestedPrivileges><requestedExecutionLevel level="asInvoker" uiAccess="false"/></requestedPrivileges></security>
  </trustInfo>
  <compatibility xmlns="urn:schemas-microsoft-com:compatibility.v1">
    <application>
      <supportedOS Id="{e2011457-1546-43c5-a5fe-008deee3d3f0}"/>
      <supportedOS Id="{35138b9a-5d96-4fbd-8e2d-a2440225f93a}"/>
      <supportedOS Id="{4a2f28e3-53b9-4441-ba9c-d69d4a4a6e38}"/>
      <supportedOS Id="{1f676c76-80e1-4239-95bb-83d0f6d0da78}"/>
      <supportedOS Id="{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}"/>
    </application>
  </compatibility>
  <application xmlns="urn:schemas-microsoft-com:asm.v3">
    <windowsSettings><longPathAware xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">true</longPathAware></windowsSettings>
  </application>
</assembly>
`

func u16(s string) []byte {
	var b bytes.Buffer
	for _, c := range utf16.Encode([]rune(s)) {
		binary.Write(&b, binary.LittleEndian, c)
	}
	return b.Bytes()
}

func pad4(b *bytes.Buffer) {
	for b.Len()%4 != 0 {
		b.WriteByte(0)
	}
}

// verBlock writes one VS_VERSIONINFO child: header, key, padding, value, then children.
func verBlock(key string, valueLen int, typ uint16, value []byte, children ...[]byte) []byte {
	var b bytes.Buffer
	binary.Write(&b, binary.LittleEndian, [3]uint16{0, uint16(valueLen), typ})
	b.Write(u16(key))
	b.Write([]byte{0, 0})
	pad4(&b)
	b.Write(value)
	for _, c := range children {
		pad4(&b)
		b.Write(c)
	}
	out := b.Bytes()
	binary.LittleEndian.PutUint16(out[0:], uint16(len(out)))
	return out
}

func versionInfo(version, desc, file, product string) []byte {
	parts := [4]uint16{}
	for i, p := range strings.SplitN(version, ".", 4) {
		n, _ := strconv.Atoi(p)
		parts[i] = uint16(n)
	}
	var fixed bytes.Buffer
	ms, ls := uint32(parts[0])<<16|uint32(parts[1]), uint32(parts[2])<<16|uint32(parts[3])
	binary.Write(&fixed, binary.LittleEndian, []uint32{0xFEEF04BD, 0x10000, ms, ls, ms, ls, 0x3F, 0, 0x40004, 1, 0, 0, 0})
	str := func(k, v string) []byte {
		return verBlock(k, len(u16(v))/2+1, 1, append(u16(v), 0, 0))
	}
	fields := [][2]string{{"CompanyName", "Helm"}, {"FileDescription", desc}, {"FileVersion", version},
		{"InternalName", strings.TrimSuffix(file, ".exe")}, {"LegalCopyright", "Helm"}, {"OriginalFilename", file},
		{"ProductName", product}, {"ProductVersion", version}}
	var kids [][]byte
	for _, f := range fields {
		k := str(f[0], f[1])
		for len(k)%4 != 0 {
			k = append(k, 0)
		}
		kids = append(kids, k)
	}
	table := verBlock("040904B0", 0, 1, nil, kids...)
	sfi := verBlock("StringFileInfo", 0, 1, nil, table)
	var tr bytes.Buffer
	binary.Write(&tr, binary.LittleEndian, uint32(0x04B00409))
	vfi := verBlock("VarFileInfo", 0, 1, nil, verBlock("Translation", 4, 0, tr.Bytes()))
	return verBlock("VS_VERSION_INFO", 52, 0, fixed.Bytes(), sfi, vfi)
}

// resource is one entry of the resource tree.
type resource struct {
	typ, id uint32
	data    []byte
}

// buildRsrc lays out the resource tree and returns the section bytes and the offsets of the OffsetToData fields that need
// relocations. The resources must be sorted by type and number.
func buildRsrc(res []resource) ([]byte, []uint32) {
	var types []uint32
	byType := map[uint32][]resource{}
	for _, r := range res {
		if byType[r.typ] == nil {
			types = append(types, r.typ)
		}
		byType[r.typ] = append(byType[r.typ], r)
	}
	var b, data bytes.Buffer
	w := func(v ...uint32) { binary.Write(&b, binary.LittleEndian, v) }
	dir := func(n int) {
		w(0, 0)
		binary.Write(&b, binary.LittleEndian, [4]uint16{0, 0, 0, uint16(n)}) // major, minor, named, numbered
	}
	// one table of types, a table of numbers for each type, a table of languages for each resource, then where the data is
	nums := uint32(16 + 8*len(types))
	langs := nums + uint32(16*len(types)+8*len(res))
	entries := langs + uint32(24*len(res))
	blobs := entries + uint32(16*len(res))
	dir(len(types))
	at := nums
	for _, t := range types {
		w(t, 0x80000000|at)
		at += uint32(16 + 8*len(byType[t]))
	}
	n := uint32(0)
	for _, t := range types {
		dir(len(byType[t]))
		for _, r := range byType[t] {
			w(r.id, 0x80000000|(langs+24*n))
			n++
		}
	}
	for i := range res {
		dir(1)
		w(0x409, entries+16*uint32(i))
	}
	var relocs []uint32
	for i, r := range res {
		relocs = append(relocs, entries+16*uint32(i))
		w(blobs+uint32(data.Len()), uint32(len(r.data)), 0, 0)
		data.Write(r.data)
		for data.Len()%4 != 0 {
			data.WriteByte(0)
		}
	}
	b.Write(data.Bytes())
	return b.Bytes(), relocs
}

// iconResources splits an .ico file into its pictures (type 3) and the group that lists them (type 14, number 1).
func iconResources(ico []byte) (pics []resource, group resource, err error) {
	if len(ico) < 6 || binary.LittleEndian.Uint16(ico[2:]) != 1 {
		return nil, group, errors.New("not an .ico file")
	}
	n := int(binary.LittleEndian.Uint16(ico[4:]))
	g := append([]byte{}, ico[:6]...)
	for i := range n {
		e := ico[6+16*i : 22+16*i]
		size, off := binary.LittleEndian.Uint32(e[8:]), binary.LittleEndian.Uint32(e[12:])
		pics = append(pics, resource{3, uint32(i + 1), ico[off : off+size]})
		g = binary.LittleEndian.AppendUint16(append(g, e[:12]...), uint16(i+1))
	}
	return pics, resource{14, 1, g}, nil
}

func coff(machine, relocType uint16, rsrc []byte, relocs []uint32) []byte {
	var b bytes.Buffer
	le := func(v any) { binary.Write(&b, binary.LittleEndian, v) }
	rawOff := uint32(20 + 40)
	relOff := rawOff + uint32(len(rsrc))
	symOff := relOff + uint32(len(relocs))*10
	le(machine)
	le(uint16(1))
	le(uint32(0))
	le(symOff)
	le(uint32(2)) // section symbol + aux
	le(uint16(0))
	le(uint16(0))
	b.Write([]byte(".rsrc\x00\x00\x00"))
	le(uint32(0))
	le(uint32(0))
	le(uint32(len(rsrc)))
	le(rawOff)
	le(relOff)
	le(uint32(0))
	le(uint16(len(relocs)))
	le(uint16(0))
	le(uint32(0x40000040))
	b.Write(rsrc)
	for _, r := range relocs {
		le(r)
		le(uint32(0)) // symbol 0 = the .rsrc section symbol
		le(relocType)
	}
	b.Write([]byte(".rsrc\x00\x00\x00"))
	le(uint32(0))
	le(int16(1))
	le(uint16(0))
	le(uint8(3))
	le(uint8(1))
	le(uint32(len(rsrc)))
	le(uint16(len(relocs)))
	le(uint16(0))
	le(uint32(0))
	le(uint16(0))
	le(uint8(0))
	b.Write([]byte{0, 0, 0})
	le(uint32(4)) // empty string table
	return b.Bytes()
}

func main() {
	version := flag.String("version", "0.0.0", "agent version")
	out := flag.String("out", ".", "directory to write the .syso files to")
	icon := flag.String("icon", "", ".ico file to add")
	desc := flag.String("desc", "Helm management agent", "what the program is, as Windows shows it")
	file := flag.String("file", "helm-agent.exe", "name of the program file")
	product := flag.String("product", "Helm", "product name")
	manifest := flag.Bool("manifest", true, "add the agent's application manifest")
	flag.Parse()
	v := strings.TrimPrefix(*version, "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	for len(strings.Split(v, ".")) < 4 {
		v += ".0"
	}
	fail := func(err error) {
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	var res []resource
	if *icon != "" {
		b, err := os.ReadFile(*icon)
		fail(err)
		pics, group, err := iconResources(b)
		fail(err)
		res = append(pics, group)
	}
	res = append(res, resource{16, 1, versionInfo(v, *desc, *file, *product)})
	if *manifest {
		res = append(res, resource{24, 1, []byte(fmt.Sprintf(manifestXML, v))})
	}
	rsrc, relocs := buildRsrc(res)
	for _, t := range []struct {
		arch    string
		machine uint16
		reloc   uint16
	}{{"amd64", 0x8664, 3}, {"arm64", 0xAA64, 2}} {
		p := filepath.Join(*out, "resource_windows_"+t.arch+".syso")
		if err := os.WriteFile(p, coff(t.machine, t.reloc, rsrc, relocs), 0o644); err != nil {
			fail(err)
		}
	}
}
