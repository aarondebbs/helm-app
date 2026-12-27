//go:build !windows

package agent

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"helm/internal/proto"
)

// Reading the USB drives of a Mac from the I/O registry. Everything stored on a drive hangs below its USB device there,
// the volumes of an APFS container included.

func macIORegUSB(ctx context.Context) ([]byte, error) {
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	return exec.CommandContext(cctx, "ioreg", "-a", "-l", "-r", "-c", "IOUSBHostDevice").Output()
}

// parsePlist reads an XML property list into maps, slices, strings, int64 and bool. Data and dates stay strings.
func parsePlist(b []byte) (any, error) {
	dec := xml.NewDecoder(bytes.NewReader(b))
	dec.Strict = false
	for {
		t, err := dec.Token()
		if err != nil {
			return nil, err
		}
		if s, ok := t.(xml.StartElement); ok && s.Name.Local != "plist" {
			return plistValue(dec, s, 0)
		}
	}
}

func plistValue(dec *xml.Decoder, s xml.StartElement, depth int) (any, error) {
	if depth > 200 {
		return nil, errors.New("property list is nested too deeply")
	}
	switch s.Name.Local {
	case "dict", "array":
		m, l, key := map[string]any{}, []any{}, ""
		for {
			t, err := dec.Token()
			if err != nil {
				return nil, err
			}
			switch x := t.(type) {
			case xml.EndElement:
				if s.Name.Local == "dict" {
					return m, nil
				}
				return l, nil
			case xml.StartElement:
				if x.Name.Local == "key" {
					if err := dec.DecodeElement(&key, &x); err != nil {
						return nil, err
					}
					continue
				}
				v, err := plistValue(dec, x, depth+1)
				if err != nil {
					return nil, err
				}
				if s.Name.Local == "dict" {
					m[key] = v
				} else {
					l = append(l, v)
				}
			}
		}
	case "true", "false":
		return s.Name.Local == "true", dec.Skip()
	}
	var str string
	if err := dec.DecodeElement(&str, &s); err != nil {
		return nil, err
	}
	if s.Name.Local == "integer" {
		n, _ := strconv.ParseInt(strings.TrimSpace(str), 0, 64)
		return n, nil
	}
	return str, nil
}

func parseIORegDisks(raw []byte) ([]usbDisk, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil // no USB devices at all
	}
	v, err := parsePlist(raw)
	if errors.Is(err, io.EOF) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading the USB devices: %w", err)
	}
	var out []usbDisk
	at := map[string]int{} // whole disk -> index; hubs show their devices twice
	var walk func(v any, dev map[string]any, disk int)
	walk = func(v any, dev map[string]any, disk int) {
		if l, ok := v.([]any); ok {
			for _, x := range l {
				walk(x, dev, disk)
			}
			return
		}
		m, ok := v.(map[string]any)
		if !ok {
			return
		}
		if _, ok := m["idVendor"].(int64); ok {
			if _, ok := m["idProduct"].(int64); ok {
				dev, disk = m, -1
			}
		}
		if bsd, _ := m["BSD Name"].(string); strings.HasPrefix(bsd, "disk") && dev != nil {
			if whole, _ := m["Whole"].(bool); whole && disk < 0 {
				i, known := at[bsd]
				if !known {
					i = len(out)
					at[bsd] = i
					out = append(out, macUSBDisk(dev, bsd))
				}
				disk = i
			}
			if disk >= 0 && !inList(out[disk].Parts, bsd) {
				out[disk].Parts = append(out[disk].Parts, bsd)
			}
		}
		walk(m["IORegistryEntryChildren"], dev, disk)
	}
	walk(v, nil, -1)
	return out, nil
}

func macUSBDisk(dev map[string]any, bsd string) usbDisk {
	str := func(keys ...string) string {
		for _, k := range keys {
			if s, _ := dev[k].(string); strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
		return ""
	}
	v, _ := dev["idVendor"].(int64)
	p, _ := dev["idProduct"].(int64)
	serial := str("USB Serial Number", "kUSBSerialNumberString")
	return usbDisk{Dev: bsd, USBDrive: proto.USBDrive{
		ID:   proto.DriveID(fmt.Sprintf("%04x", v), fmt.Sprintf("%04x", p), serial),
		Name: driveName(str("USB Vendor Name", "kUSBVendorString"), str("USB Product Name", "kUSBProductString")), NoSerial: serial == ""}}
}

var reWholeDisk = regexp.MustCompile(`^disk\d+`)

// macWholeDisks reduces disk4, disk4s2 and disk5s1 to disk4 and disk5.
func macWholeDisks(parts []string) []string {
	var out []string
	for _, p := range parts {
		if w := reWholeDisk.FindString(p); w != "" && !inList(out, w) {
			out = append(out, w)
		}
	}
	return out
}

func macOnDisk(dev string, parts []string) bool {
	return inList(macWholeDisks(parts), reWholeDisk.FindString(dev))
}
