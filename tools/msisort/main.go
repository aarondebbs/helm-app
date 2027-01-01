// Command msisort puts the rows of every table of a Windows Installer package in the order of their keys, and fails when it
// cannot. Windows looks rows up in that order. wixl and msibuild sometimes write them in another, depending on the texts in
// the package, and then Windows refuses it ("Could not load table", error 1603) although it looks right on Linux.
// The build scripts run it as their last step on a package.
//
//	go run ./tools/msisort Helm-Agent.msi
package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"unicode/utf16"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: msisort package.msi…")
		os.Exit(2)
	}
	for _, p := range os.Args[1:] {
		b, err := os.ReadFile(p)
		var done []string
		if err == nil {
			done, err = sortTables(b)
		}
		if err == nil && len(done) > 0 {
			err = os.WriteFile(p, b, 0o644)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "msisort %s: %v\n", p, err)
			os.Exit(1)
		}
		if len(done) > 0 {
			fmt.Printf("put in order in %s: %s\n", p, strings.Join(done, ", "))
		}
	}
}

var le = binary.LittleEndian

// ---- the compound file around the tables ----

const endOfChain = 0xFFFFFFFE

// streams returns for each stream where its bytes are in the file, as a list of positions of pieces of size piece.
type stream struct {
	at          []int
	piece, size int
}

func (s stream) read(b []byte) []byte {
	out := make([]byte, 0, s.size)
	for _, p := range s.at {
		n := min(s.piece, s.size-len(out))
		out = append(out, b[p:p+n]...)
	}
	return out
}

func (s stream) write(b, data []byte) {
	for _, p := range s.at {
		n := min(s.piece, len(data))
		copy(b[p:p+n], data)
		data = data[n:]
	}
}

func streams(b []byte) (out map[string]stream, err error) {
	defer func() {
		if recover() != nil { // a position outside the file
			err = errors.New("damaged compound file")
		}
	}()
	if len(b) < 512 || le.Uint64(b) != 0xE11AB1A1E011CFD0 {
		return nil, errors.New("not a Windows Installer package")
	}
	sec, mini := 1<<le.Uint16(b[30:]), 1<<le.Uint16(b[32:])
	pos := func(n uint32) int { return (int(n) + 1) * sec }
	var fatAt []uint32
	for i := range 109 {
		if n := le.Uint32(b[76+4*i:]); n < endOfChain-3 {
			fatAt = append(fatAt, n)
		}
	}
	for n, left := le.Uint32(b[68:]), le.Uint32(b[72:]); left > 0 && n < endOfChain-3; left-- {
		for i := range sec/4 - 1 {
			if v := le.Uint32(b[pos(n)+4*i:]); v < endOfChain-3 {
				fatAt = append(fatAt, v)
			}
		}
		n = le.Uint32(b[pos(n)+sec-4:])
	}
	next := func(n uint32) uint32 { return le.Uint32(b[pos(fatAt[int(n)/(sec/4)])+int(n)%(sec/4)*4:]) }
	chain := func(n uint32) (at []int) {
		for ; n < endOfChain-3; n = next(n) {
			if len(at) > len(b)/sec {
				panic("loop")
			}
			at = append(at, pos(n))
		}
		return at
	}
	miniFat := chain(le.Uint32(b[60:]))
	var store []int // the sectors that hold the small streams
	out = map[string]stream{}
	for _, d := range chain(le.Uint32(b[48:])) {
		for o := d; o < d+sec; o += 128 {
			kind, start, size := b[o+66], le.Uint32(b[o+116:]), int(le.Uint32(b[o+120:]))
			if kind == 5 {
				store = chain(start)
			}
			if kind != 2 {
				continue
			}
			var name []uint16
			for i := 0; i < int(le.Uint16(b[o+64:]))-2; i += 2 {
				name = append(name, le.Uint16(b[o+i:]))
			}
			if size >= int(le.Uint32(b[56:])) {
				out[decodeName(name)] = stream{chain(start), sec, size}
				continue
			}
			var at []int
			for n := start; n < endOfChain-3 && len(at)*mini < size; n = le.Uint32(b[miniFat[int(n)/(sec/4)]+int(n)%(sec/4)*4:]) {
				at = append(at, store[int(n)*mini/sec]+int(n)*mini%sec)
			}
			out[decodeName(name)] = stream{at, mini, size}
		}
	}
	return out, nil
}

// decodeName turns the packed names of a package into readable ones. Tables start with an exclamation mark.
func decodeName(u []uint16) string {
	const set = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz._"
	var s strings.Builder
	for _, c := range u {
		switch {
		case c >= 0x3800 && c < 0x4800:
			c -= 0x3800
			s.WriteByte(set[c&63])
			s.WriteByte(set[c>>6])
		case c >= 0x4800 && c < 0x4840:
			s.WriteByte(set[c-0x4800])
		case c == 0x4840:
			s.WriteByte('!')
		default:
			s.WriteString(string(utf16.Decode([]uint16{c})))
		}
	}
	return s.String()
}

// ---- the tables ----

type column struct {
	table, number, name uint32
	typ                 uint16
}

func (c column) key() bool { return c.typ&0x2000 != 0 }

func (c column) width(text int) int {
	switch {
	case c.typ&0x0F00 == 0x0900: // a stream
		return 2
	case c.typ&0x0800 != 0:
		return text
	case c.typ&0xFF <= 2:
		return 2
	}
	return 4
}

// A table is stored column after column.
func cells(raw []byte, widths []int) ([][]uint32, error) {
	sum := 0
	for _, w := range widths {
		sum += w
	}
	if sum == 0 || len(raw)%sum != 0 {
		return nil, fmt.Errorf("%d bytes do not fit rows of %d", len(raw), sum)
	}
	rows := make([][]uint32, len(raw)/sum)
	for _, w := range widths {
		for i := range rows {
			v := uint32(0)
			for k := range w {
				v |= uint32(raw[i*w+k]) << (8 * k)
			}
			rows[i] = append(rows[i], v)
		}
		raw = raw[len(rows)*w:]
	}
	return rows, nil
}

func uncells(rows [][]uint32, widths []int) []byte {
	var out []byte
	for c, w := range widths {
		for _, r := range rows {
			for k := range w {
				out = append(out, byte(r[c]>>(8*k)))
			}
		}
	}
	return out
}

// sortTables works on the package in b and returns the names of the tables whose order it changed.
func sortTables(b []byte) ([]string, error) {
	st, err := streams(b)
	if err != nil {
		return nil, err
	}
	pool, data := st["!_StringPool"].read(b), st["!_StringData"].read(b)
	if len(pool) < 4 {
		return nil, errors.New("no texts")
	}
	text := 2 // bytes of a reference to a text
	if le.Uint32(pool)>>31 != 0 {
		text = 3
	}
	texts := []string{""}
	for i := 4; i+4 <= len(pool); i += 4 {
		n := int(le.Uint16(pool[i:]))
		if n == 0 && le.Uint16(pool[i+2:]) != 0 && i+8 <= len(pool) { // a long one
			i += 4
			n = int(le.Uint32(pool[i:]))
		}
		if n > len(data) {
			return nil, errors.New("the texts are damaged")
		}
		texts = append(texts, string(data[:n]))
		data = data[n:]
	}
	name := func(i uint32) string {
		if int(i) < len(texts) {
			return texts[i]
		}
		return "?"
	}
	raw, err := cells(st["!_Columns"].read(b), []int{text, 2, text, 2})
	if err != nil {
		return nil, err
	}
	tables := map[string][]column{"_Columns": {{number: 1, typ: 0x2D40}, {number: 2, typ: 0x2502}, {number: 3, typ: 0x0D40}, {number: 4, typ: 0x0502}}, "_Tables": {{number: 1, typ: 0x2D40}}}
	for _, r := range raw {
		tables[name(r[0])] = append(tables[name(r[0])], column{r[0], r[1], r[2], uint16(r[3]) ^ 0x8000})
	}
	var changed []string
	for t, cols := range tables {
		s, ok := st["!"+t]
		if !ok { // empty
			continue
		}
		slices.SortFunc(cols, func(a, b column) int { return int(a.number) - int(b.number) })
		var widths []int
		for _, c := range cols {
			widths = append(widths, c.width(text))
		}
		rows, err := cells(s.read(b), widths)
		if err != nil {
			return nil, fmt.Errorf("table %s: %w", t, err)
		}
		order := func(a, b []uint32) int {
			for i, c := range cols {
				if c.key() && a[i] != b[i] {
					if a[i] < b[i] {
						return -1
					}
					return 1
				}
			}
			return 0
		}
		if !slices.IsSortedFunc(rows, order) {
			slices.SortStableFunc(rows, order)
			s.write(b, uncells(rows, widths))
			changed = append(changed, t)
		}
		for i := 1; i < len(rows); i++ {
			if order(rows[i-1], rows[i]) == 0 {
				return nil, fmt.Errorf("table %s has the same key twice", t)
			}
		}
	}
	slices.Sort(changed)
	return changed, nil
}
