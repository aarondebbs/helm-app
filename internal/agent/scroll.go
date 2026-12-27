package agent

import (
	"encoding/binary"
	"slices"
)

// Scrolling moves most of a window without changing it. Instead of sending those pixels again, the viewer is told to
// copy them from where they already are on its own screen. A copy travels in the tile stream as a tile whose data is
// 'H' 'C' and the source position (two big-endian u16), and is only sent to viewers that said they understand it.

const (
	copyStrip   = 64 // columns are compared in strips this wide
	copyMinRows = 32 // shorter moves are not worth it
	copyMinTile = 6  // fewer changed tiles than this are cheap to send as they are
)

// Copy moves the pixels at (X, Y+From) to (X, Y).
type Copy struct {
	Rect
	From int
}

// Tile is the copy as a stream tile.
func (c Copy) Tile() Tile {
	b := []byte{'H', 'C', 0, 0, 0, 0}
	binary.BigEndian.PutUint16(b[2:], uint16(c.X))
	binary.BigEndian.PutUint16(b[4:], uint16(c.Y+c.From))
	return Tile{X: c.X, Y: c.Y, W: c.W, H: c.H, JPEG: b}
}

// CopySource reads the source position from a copy tile; ok is false for a picture tile.
func (t Tile) CopySource() (x, y int, ok bool) {
	if len(t.JPEG) != 6 || t.JPEG[0] != 'H' || t.JPEG[1] != 'C' {
		return 0, 0, false
	}
	return int(binary.BigEndian.Uint16(t.JPEG[2:])), int(binary.BigEndian.Uint16(t.JPEG[4:])), true
}

// MovePixels copies a w×h block inside a 4-bytes-per-pixel image, in an order that is safe when the blocks overlap.
func MovePixels(pix []byte, stride, dx, dy, sx, sy, w, h int) {
	for i := 0; i < h; i++ {
		y := i
		if dy > sy {
			y = h - 1 - i
		}
		d, s := (dy+y)*stride+dx*4, (sy+y)*stride+sx*4
		copy(pix[d:d+w*4], pix[s:s+w*4])
	}
}

func rowHash(row []byte) uint64 {
	h := uint64(14695981039346656037)
	for ; len(row) >= 8; row = row[8:] {
		h = (h ^ binary.LittleEndian.Uint64(row)) * 0x9E3779B97F4A7C15
		h ^= h >> 29
	}
	for _, b := range row {
		h = (h ^ uint64(b)) * 1099511628211
	}
	return h
}

// DetectScroll looks for one vertical movement that explains the changed tiles. The copies it returns must be applied
// in order. They are a proposal: the caller applies them to its copy of the viewer's picture and compares again, so a
// wrong one costs bytes but can never leave a wrong picture.
func DetectScroll(prev, cur []byte, w, h int, rects []Rect) []Copy {
	if len(rects) < copyMinTile || len(prev) != len(cur) {
		return nil
	}
	n := (w + copyStrip - 1) / copyStrip
	lo, hi := make([]int, n), make([]int, n)
	for _, r := range rects {
		for s := r.X / copyStrip; s < n && s*copyStrip < r.X+r.W; s++ {
			if hi[s] == 0 {
				lo[s] = r.Y
			}
			lo[s], hi[s] = min(lo[s], r.Y), max(hi[s], r.Y+r.H)
		}
	}
	hp, hc := make([][]uint64, n), make([][]uint64, n)
	votes := make([]int, 2*h+1)
	for s := 0; s < n; s++ {
		if hi[s]-lo[s] < copyMinRows {
			continue
		}
		x0, x1 := s*copyStrip*4, min(w, (s+1)*copyStrip)*4
		a, b := make([]uint64, hi[s]-lo[s]), make([]uint64, hi[s]-lo[s])
		for i := range a {
			o := (lo[s] + i) * w * 4
			a[i], b[i] = rowHash(prev[o+x0:o+x1]), rowHash(cur[o+x0:o+x1])
		}
		hp[s], hc[s] = a, b
		if s%2 == 1 && n > 8 {
			continue // half the strips are plenty to find the distance
		}
		at := make(map[uint64]int, len(a))
		for i, v := range a {
			if _, dup := at[v]; dup {
				at[v] = -1 // blank and repeated rows say nothing about the distance
			} else {
				at[v] = i
			}
		}
		for i, v := range b {
			if v == a[i] {
				continue
			}
			if j, ok := at[v]; ok && j >= 0 {
				votes[i-j+h]++
			}
		}
	}
	best := 0
	for d, v := range votes {
		if v > votes[best] {
			best = d
		}
	}
	dy := best - h
	if votes[best] < copyMinRows || dy == 0 {
		return nil
	}
	var out []Copy
	for s := 0; s < n; s++ {
		a, b := hp[s], hc[s]
		for i := max(0, dy); i < min(len(b), len(b)+dy); {
			if b[i] != a[i-dy] {
				i++
				continue
			}
			start, moved := i, 0
			for i < min(len(b), len(b)+dy) && b[i] == a[i-dy] {
				if b[i] != a[i] {
					moved++
				}
				i++
			}
			if i-start < copyMinRows || moved < 8 {
				continue
			}
			c := Copy{Rect{s * copyStrip, lo[s] + start, min(w, (s+1)*copyStrip) - s*copyStrip, i - start}, -dy}
			if k := slices.IndexFunc(out, func(o Copy) bool { return o.Y == c.Y && o.H == c.H && o.X+o.W == c.X }); k >= 0 {
				out[k].W += c.W
			} else {
				out = append(out, c)
			}
		}
	}
	// Runs in one strip must not overwrite pixels a later one still needs.
	slices.SortStableFunc(out, func(a, b Copy) int {
		if dy > 0 {
			return b.Y - a.Y
		}
		return a.Y - b.Y
	})
	return out
}
