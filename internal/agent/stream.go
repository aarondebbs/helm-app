package agent

import (
	"errors"
	"fmt"
	"image/png"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"helm/internal/ws"
)

// Streamer turns captured pictures into the screen stream. It is shared by the Windows and the Mac helper: they capture
// and inject input, everything in between (what changed, how to encode it, when the link can take more) is here.
//
// Ready, Frame, Tune and Refresh belong to the capture goroutine. Compression and sending run in their own goroutine, so
// the next picture can be captured while the previous one is on its way out.
type Streamer struct {
	c     messageWriter
	pacer *Pacer
	jobs  chan encJob
	fail  chan struct{}
	done  sync.WaitGroup

	w, h  int
	prev  []byte // what the viewer has, or will have once everything queued has arrived
	force bool
	soft  SoftMap
	fps   int // the viewer's choice: at most this many pictures per second
	q     int // the viewer's choice: at most this JPEG quality
	copy  bool

	queued  atomic.Int32
	mu      sync.Mutex
	jpegBPP float64 // bytes per pixel of recent JPEG regions, converted to quality 50
	flatBPP float64

	encNs, encN atomic.Int64 // for the statistics line
}

type messageWriter interface {
	WriteMessage(op int, data []byte) error
}

const (
	sharpQuality = 90
	minQuality   = 25
	sharpenAfter = 300 * time.Millisecond
	frameBudget  = 0.1       // seconds of link time one picture should take at most
	guessRate    = 300 << 10 // bytes per second assumed until the link has been measured
	slowRate     = 3 << 20   // below this it pays to compress harder
)

var errStreamEnded = errors.New("the screen stream ended")

// encJob is one frame's worth of changed regions, already copied out so the capture buffer can be reused.
type encJob struct {
	copies   []Copy
	rects    []Rect
	pix      [][]byte
	flat     []bool // palette PNG candidates (text, UI); the rest are JPEG
	quality  int
	level    png.CompressionLevel
	expected int // bytes announced to the pacer
}

// NewStreamer starts a stream with the given ceilings. Close must be called to end it.
func NewStreamer(c messageWriter, fps, quality int) *Streamer {
	s := &Streamer{c: c, pacer: NewPacer(), jobs: make(chan encJob, 1), fail: make(chan struct{}), force: true, fps: fps, q: quality,
		jpegBPP: 0.12, flatBPP: 0.04}
	s.done.Add(1)
	go func() {
		defer s.done.Done()
		for job := range s.jobs {
			if s.send(job) != nil {
				close(s.fail)
				for range s.jobs { // drain so the producer never blocks
				}
				return
			}
		}
	}()
	return s
}

// Close waits for what is queued and stops the sender.
func (s *Streamer) Close() { close(s.jobs); s.done.Wait() }

// Failed is closed when the connection could not be written to any more.
func (s *Streamer) Failed() <-chan struct{} { return s.fail }

// Ack is the viewer's acknowledgement of picture n.
func (s *Streamer) Ack(n int) { s.pacer.Ack(time.Now(), n) }

// Tune applies the viewer's settings.
func (s *Streamer) Tune(m InputMsg) {
	if m.Q >= 20 && m.Q <= 90 {
		s.q = m.Q
	}
	if m.FPS >= 1 && m.FPS <= 60 {
		s.fps = m.FPS
	}
	s.copy = m.Copy
}

// Refresh sends the whole picture again.
func (s *Streamer) Refresh() { s.force = true }

// Reroute is called when the pictures take another way to the viewer. With lost, some never arrived: start afresh.
func (s *Streamer) Reroute(lost bool) {
	s.pacer.Reroute(lost)
	if lost {
		s.force = true
	}
}

// Interval is the shortest time between two pictures.
func (s *Streamer) Interval() time.Duration { return time.Second / time.Duration(max(1, s.fps)) }

// Ready reports whether a picture captured now could be sent soon. While the link is full there is no point in
// capturing: a later picture will be newer.
func (s *Streamer) Ready() bool { return s.queued.Load() < 2 && s.pacer.CanSend(time.Now()) }

// Perf is the statistics message for the viewer; grab is the average capture time in milliseconds.
func (s *Streamer) Perf(grab int64) map[string]any {
	enc := int64(0)
	if n := s.encN.Swap(0); n > 0 {
		enc = s.encNs.Swap(0) / n / 1e6
	}
	rate, known := s.pacer.Rate()
	m := map[string]any{"t": "perf", "grab": grab, "enc": enc, "win": s.pacer.InFlight(), "net": int(s.pacer.Floor()), "target": s.fps}
	if known {
		m["cap"] = int(rate / 1024) // what the link carries, in KB per second
	}
	return m
}

// Frame sends what changed in cur, a BGRA picture of w by h pixels. same tells that cur is known to be the picture of
// the previous call. cur may be reused as soon as Frame returns.
func (s *Streamer) Frame(cur []byte, w, h int, same bool) error {
	now := time.Now()
	if w != s.w || h != s.h || len(s.prev) != len(cur) {
		s.w, s.h, s.force = w, h, true
		s.prev = make([]byte, len(cur))
		if err := s.c.WriteMessage(ws.OpText, []byte(fmt.Sprintf(`{"t":"screen","w":%d,"h":%d}`, w, h))); err != nil {
			return err
		}
	}
	var rects []Rect
	var copies []Copy
	switch {
	case s.force:
		s.force = false
		s.soft.Reset(w, h)
		rects = ChangedRects(nil, cur, w, h, TileSize)
	case !same:
		rects = ChangedRects(s.prev, cur, w, h, TileSize)
		if s.copy {
			if copies = DetectScroll(s.prev, cur, w, h, rects); len(copies) > 0 {
				for _, c := range copies {
					MovePixels(s.prev, w*4, c.X, c.Y, c.X, c.Y+c.From, c.W, c.H)
				}
				s.soft.Move(copies, now)
				rects = ChangedRects(s.prev, cur, w, h, TileSize)
			}
		}
		for i, r := range rects {
			rects[i] = TrimRect(s.prev, cur, w, h, r)
		}
	}
	if len(rects) == 0 && len(copies) == 0 {
		return s.sharpen(cur, now)
	}
	flat := make([]bool, len(rects))
	parallel(len(rects), func(i int) { flat[i] = FlatBGRA(cur, w, rects[i]) })
	merged, mflat := MergeRuns(cur, w, rects, flat)
	q := s.quality(merged, mflat)
	for i, r := range merged {
		if mflat[i] || q >= sharpQuality-2 {
			s.soft.Sharp(r, w, h)
		} else {
			s.soft.Soft(r, now)
		}
	}
	for _, r := range rects {
		CopyRect(s.prev, cur, w, r)
	}
	if err := s.queue(cur, copies, merged, mflat, q); err != nil {
		return err
	}
	return s.sharpen(cur, now)
}

// quality picks the JPEG quality at which this picture takes no more than frameBudget to send.
func (s *Streamer) quality(rects []Rect, flat []bool) int {
	rate, known := s.pacer.Rate()
	if !known {
		rate = max(rate, guessRate)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	pix, room := 0, rate*frameBudget
	for i, r := range rects {
		if flat[i] {
			room -= s.flatBPP * float64(r.W*r.H)
		} else {
			pix += r.W * r.H
		}
	}
	q := s.q
	for q > minQuality && float64(pix)*s.jpegBPP*jpegSize(q) > room {
		q -= 5
	}
	return max(min(minQuality, s.q), q)
}

// jpegSize is roughly how much larger a JPEG is than the same picture at quality 50.
func jpegSize(q int) float64 {
	switch {
	case q <= 50:
		return 0.4 + 0.6*float64(q)/50
	case q <= 75:
		return 1 + 0.65*float64(q-50)/25
	}
	return 1.65 + 1.65*float64(q-75)/15
}

// sharpen sends parts of the picture again that went out at a low quality and have been still since, a little at a
// time so that it never holds up a real change.
func (s *Streamer) sharpen(cur []byte, now time.Time) error {
	if s.soft.Len() == 0 || s.queued.Load() > 1 || !s.pacer.Quiet() {
		return nil
	}
	rate, known := s.pacer.Rate()
	if !known {
		rate = max(rate, guessRate)
	}
	s.mu.Lock()
	pix := rate * frameBudget / (s.jpegBPP * jpegSize(sharpQuality))
	s.mu.Unlock()
	rects := s.soft.Take(now, sharpenAfter, int(pix), s.w, s.h)
	if len(rects) == 0 {
		return nil
	}
	return s.queue(cur, nil, rects, make([]bool, len(rects)), sharpQuality)
}

func (s *Streamer) queue(cur []byte, copies []Copy, rects []Rect, flat []bool, q int) error {
	job := encJob{copies: copies, rects: rects, pix: make([][]byte, len(rects)), flat: flat, quality: q, level: png.BestSpeed}
	if r, _ := s.pacer.Rate(); r < slowRate {
		job.level = png.DefaultCompression
	}
	parallel(len(rects), func(i int) { job.pix[i] = RectRGBA(cur, s.w, rects[i]) })
	s.mu.Lock()
	for i, r := range rects {
		if flat[i] {
			job.expected += int(s.flatBPP * float64(r.W*r.H))
		} else {
			job.expected += int(s.jpegBPP * jpegSize(q) * float64(r.W*r.H))
		}
	}
	s.mu.Unlock()
	s.pacer.Expect(job.expected)
	s.queued.Add(1)
	select {
	case s.jobs <- job:
		return nil
	case <-s.fail:
		return errStreamEnded
	}
}

// send compresses a job and writes it, followed by the marker the viewer acknowledges once the picture is drawn.
func (s *Streamer) send(job encJob) error {
	start := time.Now()
	tiles := make([]Tile, len(job.rects))
	parallel(len(job.rects), func(i int) {
		r := job.rects[i]
		tiles[i] = Tile{X: r.X, Y: r.Y, W: r.W, H: r.H, JPEG: EncodeRegion(job.pix[i], r.W, r.H, job.flat[i], job.quality, job.level)}
	})
	s.encNs.Add(int64(time.Since(start)))
	s.encN.Add(1)
	s.learn(job, tiles)
	all := make([]Tile, 0, len(job.copies)+len(tiles))
	for _, c := range job.copies {
		all = append(all, c.Tile())
	}
	all = append(all, tiles...)
	var batches [][]byte
	total := 0
	for len(all) > 0 { // batches keep each WebSocket message modest
		n, size := 0, 0
		for n < len(all) && (n == 0 || size+len(all[n].JPEG) < 512<<10) && n < 200 {
			size += len(all[n].JPEG)
			n++
		}
		b := EncodeTiles(all[:n])
		batches, all, total = append(batches, b), all[n:], total+len(b)
	}
	seq := s.pacer.Sent(time.Now(), total, job.expected)
	s.queued.Add(-1)
	for _, b := range batches {
		if err := s.c.WriteMessage(ws.OpBinary, b); err != nil {
			return err
		}
	}
	return s.c.WriteMessage(ws.OpText, []byte(fmt.Sprintf(`{"t":"fr","n":%d}`, seq)))
}

// learn updates the bytes-per-pixel estimates that choose the quality of the next picture.
func (s *Streamer) learn(job encJob, tiles []Tile) {
	var jp, jb, fp, fb float64
	for i, t := range tiles {
		if job.flat[i] {
			fp, fb = fp+float64(t.W*t.H), fb+float64(len(t.JPEG))
		} else {
			jp, jb = jp+float64(t.W*t.H), jb+float64(len(t.JPEG))
		}
	}
	const enough = 4 * TileSize * TileSize // small pictures are mostly header and say little
	s.mu.Lock()
	defer s.mu.Unlock()
	if jp >= enough {
		s.jpegBPP += (jb/jp/jpegSize(job.quality) - s.jpegBPP) * 0.4
	}
	if fp >= enough {
		s.flatBPP += (fb/fp - s.flatBPP) * 0.4
	}
}

// parallel runs f(0) to f(n-1) on all processors and waits.
func parallel(n int, f func(i int)) {
	workers := min(n, max(1, runtime.NumCPU()))
	if workers <= 1 {
		for i := 0; i < n; i++ {
			f(i)
		}
		return
	}
	var next atomic.Int64
	var wg sync.WaitGroup
	for k := 0; k < workers; k++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := int(next.Add(1)) - 1; i < n; i = int(next.Add(1)) - 1 {
				f(i)
			}
		}()
	}
	wg.Wait()
}
