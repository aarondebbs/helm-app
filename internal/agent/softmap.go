package agent

import "time"

const softBlock = 16

// SoftMap remembers which parts of the viewer's picture are lower-quality JPEG, in blocks of softBlock pixels, so they
// can be sent again sharply once they stop changing.
type SoftMap struct {
	w, h int
	at   []int64 // when the block was last sent softly (Unix ms), 0 when it is sharp
	n    int     // soft blocks
	next int     // tile where the next Take starts, so every part of the screen gets its turn
}

// Reset forgets everything and sets the frame size in pixels.
func (s *SoftMap) Reset(w, h int) {
	s.w, s.h = (w+softBlock-1)/softBlock, (h+softBlock-1)/softBlock
	s.at, s.n, s.next = make([]int64, s.w*s.h), 0, 0
}

func (s *SoftMap) set(i int, v int64) {
	if (s.at[i] != 0) != (v != 0) {
		if v != 0 {
			s.n++
		} else {
			s.n--
		}
	}
	s.at[i] = v
}

// Soft marks every block the region touches.
func (s *SoftMap) Soft(r Rect, now time.Time) {
	for y := r.Y / softBlock; y < s.h && y*softBlock < r.Y+r.H; y++ {
		for x := r.X / softBlock; x < s.w && x*softBlock < r.X+r.W; x++ {
			s.set(y*s.w+x, now.UnixMilli())
		}
	}
}

// Sharp clears the blocks that lie completely inside the region (or reach the frame's edge with it).
func (s *SoftMap) Sharp(r Rect, w, h int) {
	for y := (r.Y + softBlock - 1) / softBlock; y < s.h && (min((y+1)*softBlock, h) <= r.Y+r.H); y++ {
		for x := (r.X + softBlock - 1) / softBlock; x < s.w && (min((x+1)*softBlock, w) <= r.X+r.W); x++ {
			s.set(y*s.w+x, 0)
		}
	}
}

// Move follows copies: a block that received soft pixels is soft too.
func (s *SoftMap) Move(copies []Copy, now time.Time) {
	if s.n == 0 || len(copies) == 0 {
		return
	}
	old := append([]int64(nil), s.at...)
	for _, c := range copies {
		for y := c.Y / softBlock; y < s.h && y*softBlock < c.Y+c.H; y++ {
			for x := c.X / softBlock; x < s.w && x*softBlock < c.X+c.W; x++ {
				top := max(0, y*softBlock+c.From) / softBlock
				bottom := min(s.h-1, max(0, y*softBlock+c.From+softBlock-1)/softBlock)
				for sy := top; sy <= bottom; sy++ {
					if old[sy*s.w+x] != 0 {
						s.set(y*s.w+x, now.UnixMilli())
					}
				}
			}
		}
	}
}

// Take returns regions that have been soft and still for at least age, up to about maxPix pixels, and clears them.
func (s *SoftMap) Take(now time.Time, age time.Duration, maxPix, w, h int) []Rect {
	if s.n == 0 {
		return nil
	}
	const per = TileSize / softBlock
	tw, th := (s.w+per-1)/per, (s.h+per-1)/per
	limit := now.Add(-age).UnixMilli()
	var out []Rect
	start := s.next
	for k, pix := 0, 0; k < tw*th && pix < maxPix; k++ {
		t := (start + k) % (tw * th)
		x0, y0, x1, y1 := s.w, s.h, -1, -1
		for y := t / tw * per; y < min(s.h, (t/tw+1)*per); y++ {
			for x := t % tw * per; x < min(s.w, (t%tw+1)*per); x++ {
				if v := s.at[y*s.w+x]; v != 0 && v <= limit {
					x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
				}
			}
		}
		if x1 < 0 {
			continue
		}
		r := Rect{x0 * softBlock, y0 * softBlock, 0, 0}
		r.W, r.H = min(w, (x1+1)*softBlock)-r.X, min(h, (y1+1)*softBlock)-r.Y
		s.Sharp(r, w, h)
		out = append(out, r)
		pix += r.W * r.H
		s.next = t + 1
	}
	return out
}

// Len is the number of soft blocks.
func (s *SoftMap) Len() int { return s.n }
