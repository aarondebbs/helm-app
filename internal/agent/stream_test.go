package agent

import (
	"bytes"
	"encoding/json"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math/rand"
	"sync"
	"testing"
	"time"

	"helm/internal/ws"
)

// ---- pacer ----

// pacerLink plays pictures over a virtual link and returns how many arrived in the last second and how old the last
// one was on arrival.
type pacerLink struct {
	p     *Pacer
	now   time.Time
	free  time.Time // when the link has transmitted everything queued
	rate  float64
	rtt   time.Duration
	queue []struct {
		n    int
		at   time.Time
		sent time.Time
	}
	acks int
	age  time.Duration
}

func (l *pacerLink) run(d time.Duration, size func() int, every time.Duration) {
	next := l.now
	l.acks, l.age = 0, 0
	for end := l.now.Add(d); l.now.Before(end); l.now = l.now.Add(time.Millisecond) {
		for len(l.queue) > 0 && !l.queue[0].at.After(l.now) {
			q := l.queue[0]
			l.queue = l.queue[1:]
			l.p.Ack(l.now, q.n)
			l.acks++
			l.age = max(l.age, l.now.Sub(q.sent))
		}
		if l.now.Before(next) || !l.p.CanSend(l.now) {
			continue
		}
		next = l.now.Add(every)
		n := size()
		seq := l.p.Sent(l.now, n, 0)
		if l.free.Before(l.now) {
			l.free = l.now
		}
		l.free = l.free.Add(time.Duration(float64(n) / l.rate * float64(time.Second)))
		l.queue = append(l.queue, struct {
			n    int
			at   time.Time
			sent time.Time
		}{seq, l.free.Add(l.rtt), l.now})
	}
}

func newPacerLink(rate float64, rtt time.Duration) *pacerLink {
	now := time.Unix(1000, 0)
	return &pacerLink{p: NewPacer(), now: now, rate: rate, rtt: rtt}
}

func fixed(n int) func() int { return func() int { return n } }

func TestPacerFillsALongLinkWithoutQueueing(t *testing.T) {
	l := newPacerLink(500<<10, 230*time.Millisecond)
	l.run(4*time.Second, fixed(20<<10), 16*time.Millisecond)
	l.run(4*time.Second, fixed(20<<10), 16*time.Millisecond)
	if l.acks < 85 { // the link carries 25 a second; now and then it runs empty once to measure the delay
		t.Errorf("only %d of 100 pictures arrived: the link is not kept busy", l.acks)
	}
	if l.age > 450*time.Millisecond {
		t.Errorf("pictures were up to %v old: a queue has built up", l.age)
	}
}

func TestPacerOneBigPictureDoesNotSlowDownTheNextOnes(t *testing.T) {
	l := newPacerLink(450<<10, 230*time.Millisecond)
	l.run(3*time.Second, fixed(3<<10), 16*time.Millisecond)
	l.p.Sent(l.now, 0, 0) // keep numbering honest: nothing travels in an empty picture
	l.p.Ack(l.now, l.p.seq)
	l.queue = nil
	one := true
	l.run(1200*time.Millisecond, func() int {
		if one {
			one = false
			return 250 << 10
		}
		return 3 << 10
	}, 16*time.Millisecond)
	l.run(2*time.Second, fixed(3<<10), 16*time.Millisecond)
	if l.acks < 110 {
		t.Errorf("%d pictures in the 2 seconds after a big one, want about 120", l.acks)
	}
}

func TestPacerFollowsAChangingLink(t *testing.T) {
	l := newPacerLink(2<<20, 60*time.Millisecond)
	l.run(5*time.Second, fixed(40<<10), 16*time.Millisecond)
	l.rate = 200 << 10
	l.run(6*time.Second, fixed(20<<10), 16*time.Millisecond)
	l.run(3*time.Second, fixed(20<<10), 16*time.Millisecond)
	if l.age > 500*time.Millisecond || l.acks < 26 {
		t.Errorf("after the link became slower: %d pictures of 30, up to %v old", l.acks, l.age)
	}
	l.rate = 2 << 20
	l.run(6*time.Second, fixed(40<<10), 16*time.Millisecond)
	l.run(2*time.Second, fixed(40<<10), 16*time.Millisecond)
	if l.acks < 85 { // 51 a second fit
		t.Errorf("after the link recovered: %d pictures in 2 s, want about 100", l.acks)
	}
	l.rtt = 300 * time.Millisecond // another route
	l.run(12*time.Second, fixed(40<<10), 16*time.Millisecond)
	l.run(2*time.Second, fixed(40<<10), 16*time.Millisecond)
	if l.acks < 40 {
		t.Errorf("after the route became longer: %d pictures in 2 s", l.acks)
	}
}

func TestPacerFastLinkIsNotLimited(t *testing.T) {
	l := newPacerLink(100<<20, 2*time.Millisecond)
	l.run(3*time.Second, fixed(60<<10), 16*time.Millisecond)
	if l.acks < 170 {
		t.Errorf("%d pictures in 3 s on a local network", l.acks)
	}
}

func TestPacerWithoutAcknowledgements(t *testing.T) {
	p, now := NewPacer(), time.Unix(1000, 0)
	n := 0
	for i := 0; i < 8000; i++ { // an old viewer must still get pictures
		if p.CanSend(now) {
			p.Sent(now, 1000, 0)
			n++
		}
		now = now.Add(time.Millisecond)
	}
	if n < 60 || n > 90 {
		t.Errorf("%d pictures in 8 s to a viewer that never acknowledges", n)
	}
	// a viewer that stops acknowledging does not freeze for ever
	p.Ack(now, p.seq)
	for p.CanSend(now) {
		p.Sent(now, 10000, 0)
	}
	if now = now.Add(11 * time.Second); !p.CanSend(now) {
		t.Error("a lost acknowledgement froze the stream")
	}
}

// ---- scrolling ----

func randomPage(r *rand.Rand, w, h int) []byte { // rows of "text" with blank lines between them
	p := bytes.Repeat([]byte{250}, w*h*4)
	for y := 0; y < h; y++ {
		if y%18 > 11 {
			continue
		}
		for x := 0; x < w; x++ {
			if r.Intn(3) == 0 {
				p[(y*w+x)*4], p[(y*w+x)*4+1], p[(y*w+x)*4+2] = byte(r.Intn(2)*60), 40, 40
			}
		}
	}
	return p
}

func TestDetectScroll(t *testing.T) {
	const w, h = 640, 512
	r := rand.New(rand.NewSource(1))
	page := randomPage(r, w, 3000)
	for _, dy := range []int{1, 7, 40, 120, 300, -1, -7, -40, -120, -300} {
		prev := append([]byte(nil), page[1000*w*4:(1000+h)*w*4]...)
		cur := append([]byte(nil), page[(1000+dy)*w*4:(1000+dy+h)*w*4]...)
		copy(cur[:50*w*4], prev[:50*w*4]) // a fixed toolbar
		rects := ChangedRects(prev, cur, w, h, TileSize)
		before := 0
		for _, x := range rects {
			before += x.W * x.H
		}
		got := DetectScroll(prev, cur, w, h, rects)
		if len(got) == 0 {
			t.Errorf("scroll by %d not found", dy)
			continue
		}
		for _, c := range got {
			if c.From != dy {
				t.Fatalf("scroll by %d reported as %d", dy, c.From)
			}
			MovePixels(prev, w*4, c.X, c.Y, c.X, c.Y+c.From, c.W, c.H)
		}
		wrong := 0
		for i := 0; i < w*h; i++ {
			if prev[i*4] != cur[i*4] {
				wrong++
			}
		}
		if limit := (max(dy, -dy) + 4) * w; wrong > limit {
			t.Errorf("scroll by %d: %d pixels still differ, only the new rows (%d) should", dy, wrong, limit)
		}
	}
	// different content is not a scroll
	a, b := randomPage(r, w, h), randomPage(r, w, h)
	if got := DetectScroll(a, b, w, h, ChangedRects(a, b, w, h, TileSize)); len(got) > 0 {
		t.Errorf("found a scroll between unrelated pictures: %v", got)
	}
}

func TestCopyTileRoundTrip(t *testing.T) {
	c := Copy{Rect{64, 200, 128, 300}, -120}
	got, err := DecodeTiles(EncodeTiles([]Tile{c.Tile()}))
	if err != nil || len(got) != 1 {
		t.Fatal(err)
	}
	x, y, ok := got[0].CopySource()
	if !ok || x != 64 || y != 80 || got[0].H != 300 {
		t.Fatalf("%v %d %d %v", got[0], x, y, ok)
	}
	if _, _, ok := (Tile{JPEG: []byte{0xFF, 0xD8, 1, 2, 3, 4}}).CopySource(); ok {
		t.Error("a JPEG was taken for a copy")
	}
}

// ---- trimming and sharpening ----

func TestTrimRect(t *testing.T) {
	const w, h = 200, 150
	prev, cur := make([]byte, w*h*4), make([]byte, w*h*4)
	cur[(20*w+40)*4] = 1
	cur[(35*w+47)*4+2] = 1
	if got := TrimRect(prev, cur, w, h, Rect{0, 0, 128, 128}); got != (Rect{32, 16, 16, 32}) {
		t.Errorf("trimmed to %v", got)
	}
	cur[(149*w+199)*4] = 1
	if got := TrimRect(prev, cur, w, h, Rect{128, 128, 72, 22}); got != (Rect{192, 144, 8, 6}) {
		t.Errorf("at the corner: %v", got)
	}
}

func TestSoftMap(t *testing.T) {
	const w, h = 500, 300
	var s SoftMap
	s.Reset(w, h)
	now := time.Now()
	s.Soft(Rect{0, 0, w, h}, now)
	if got := s.Take(now, time.Second, 1<<30, w, h); got != nil {
		t.Errorf("not still for long enough, got %v", got)
	}
	now = now.Add(2 * time.Second)
	first := s.Take(now, time.Second, 20000, w, h)
	if len(first) != 2 {
		t.Errorf("the size limit was ignored: %v", first)
	}
	total := 0
	for _, r := range append(first, s.Take(now, time.Second, 1<<30, w, h)...) {
		total += r.W * r.H
	}
	if total != w*h || s.Len() != 0 {
		t.Errorf("took %d of %d pixels, %d blocks left", total, w*h, s.Len())
	}
	s.Soft(Rect{0, 160, 64, 32}, now)
	s.Move([]Copy{{Rect{0, 40, 64, 32}, 120}}, now)
	if got := s.Take(now.Add(time.Second), 0, 1<<30, w, h); len(got) != 2 || got[0].Y > 40 || got[0].Y+got[0].H < 72 {
		t.Errorf("softness did not follow the copy: %v", got)
	}
	s.Soft(Rect{16, 16, 32, 32}, now)
	s.Sharp(Rect{0, 0, 40, 64}, w, h)
	if s.Len() != 2 {
		t.Errorf("%d blocks soft, want the 2 only partly covered", s.Len())
	}
}

// ---- the whole stream ----

// drawingViewer applies the stream like a viewer does and acknowledges every picture.
type drawingViewer struct {
	mu     sync.Mutex
	fb     *image.RGBA
	s      *Streamer
	bytes  int
	copies int
	t      *testing.T
}

func (v *drawingViewer) WriteMessage(op int, d []byte) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if op == ws.OpText {
		var m struct {
			T       string
			W, H, N int
		}
		_ = json.Unmarshal(d, &m)
		if m.T == "screen" {
			v.fb = image.NewRGBA(image.Rect(0, 0, m.W, m.H))
		}
		if m.T == "fr" && v.s != nil {
			v.s.Ack(m.N)
		}
		return nil
	}
	v.bytes += len(d)
	tiles, err := DecodeTiles(d)
	if err != nil {
		v.t.Error(err)
	}
	for _, t := range tiles {
		if x, y, ok := t.CopySource(); ok {
			v.copies++
			MovePixels(v.fb.Pix, v.fb.Stride, t.X, t.Y, x, y, t.W, t.H)
			continue
		}
		var img image.Image
		if t.JPEG[0] == 0x89 {
			img, err = png.Decode(bytes.NewReader(t.JPEG))
		} else {
			img, err = jpeg.Decode(bytes.NewReader(t.JPEG))
		}
		if err != nil || img.Bounds().Dx() != t.W || img.Bounds().Dy() != t.H {
			v.t.Errorf("bad tile %dx%d: %v", t.W, t.H, err)
			continue
		}
		draw.Draw(v.fb, image.Rect(t.X, t.Y, t.X+t.W, t.Y+t.H), img, image.Point{}, draw.Src)
	}
	return nil
}

func (v *drawingViewer) worst(cur []byte, from int) (worst int) { // from: first byte to compare
	v.mu.Lock()
	defer v.mu.Unlock()
	for i := from; i < len(cur); i += 4 {
		for c := 0; c < 3; c++ {
			d := int(cur[i+c]) - int(v.fb.Pix[i+2-c])
			worst = max(worst, d, -d)
		}
	}
	return worst
}

func newDrawingStream(t *testing.T, copy bool) (*Streamer, *drawingViewer) {
	v := &drawingViewer{t: t}
	v.mu.Lock()
	s := NewStreamer(v, 60, 60)
	v.s = s
	v.mu.Unlock()
	s.Tune(InputMsg{Q: 60, FPS: 60, Copy: copy})
	return s, v
}

// drain waits until everything queued has been drawn.
func drain(s *Streamer) {
	for s.queued.Load() > 0 || s.pacer.InFlight() > 0 {
		time.Sleep(time.Millisecond)
	}
}

// Whatever happens on the screen, a viewer must end up with exactly the PC's picture when it is all text.
func TestStreamTextArrivesExactly(t *testing.T) {
	const w, h = 700, 530
	for _, withCopy := range []bool{true, false} {
		r := rand.New(rand.NewSource(2))
		page := randomPage(r, w, 4000)
		s, v := newDrawingStream(t, withCopy)
		off := 1000
		cur := make([]byte, w*h*4)
		for i := 0; i < 80; i++ {
			switch r.Intn(4) {
			case 0, 1:
				off = min(3000, max(0, off+r.Intn(241)-120))
				copy(cur, page[off*w*4:(off+h)*w*4])
			case 2: // typing, or a small window appearing
				x, y, bw, bh := r.Intn(w-100), r.Intn(h-100), r.Intn(100)+1, r.Intn(100)+1
				for yy := y; yy < y+bh; yy++ {
					copy(cur[(yy*w+x)*4:(yy*w+x+bw)*4], bytes.Repeat([]byte{byte(i), 90, 200, 250}, bw))
				}
			case 3: // a pane scrolls while the rest stays
				y := r.Intn(200)
				for yy := y; yy < y+200; yy++ {
					o := ((off+yy+i*13)%3900*w + 100) * 4
					copy(cur[(yy*w+100)*4:(yy*w+500)*4], page[o:])
				}
			}
			if err := s.Frame(cur, w, h, false); err != nil {
				t.Fatal(err)
			}
			if i%5 == 0 {
				drain(s)
				if d := v.worst(cur, 0); d != 0 {
					t.Fatalf("step %d (copies %v): the viewer's picture differs by %d", i, withCopy, d)
				}
			}
		}
		drain(s)
		if withCopy != (v.copies > 0) {
			t.Errorf("copies allowed %v, used %d", withCopy, v.copies)
		}
		t.Logf("copies %v: %d KB", withCopy, v.bytes>>10)
		s.Close()
	}
}

func TestStreamSharpensWhatIsStillWhileSomethingElseMoves(t *testing.T) {
	const w, h = 640, 384
	s, v := newDrawingStream(t, true)
	defer s.Close()
	cur := make([]byte, w*h*4)
	r := rand.New(rand.NewSource(3))
	for i := 0; i < w*h; i++ { // fine grey noise over slowly changing colour: JPEG blurs fine colour at every quality
		g := byte(i%w/4 + r.Intn(40))
		cur[i*4], cur[i*4+1], cur[i*4+2], cur[i*4+3] = g, g+byte(i%w/10), g+byte(i/w/12), 255
	}
	deadline := time.Now().Add(3 * time.Second)
	soft := 0
	for n := 0; time.Now().Before(deadline); n++ {
		copy(cur[:16], bytes.Repeat([]byte{byte(n), 0, 0, 255}, 4)) // a spinner that never stops
		if err := s.Frame(cur, w, h, false); err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			drain(s)
			soft = v.worst(cur, TileSize*w*4)
		}
		time.Sleep(10 * time.Millisecond)
	}
	drain(s)
	if d := v.worst(cur, TileSize*w*4); s.soft.Len() > 4 || d >= soft {
		t.Errorf("%d blocks still soft, worst error %d (was %d)", s.soft.Len(), d, soft)
	}
}

func TestStreamRefreshAndResize(t *testing.T) {
	s, v := newDrawingStream(t, true)
	defer s.Close()
	a := textLikeTile(300, 200)
	_ = s.Frame(a, 300, 200, false)
	drain(s)
	v.mu.Lock()
	clear(v.fb.Pix) // the viewer lost its picture
	v.mu.Unlock()
	_ = s.Frame(a, 300, 200, true)
	drain(s)
	if v.worst(a, 0) == 0 {
		t.Fatal("an unchanged picture was sent again without being asked for")
	}
	s.Refresh()
	_ = s.Frame(a, 300, 200, true)
	drain(s)
	if d := v.worst(a, 0); d != 0 {
		t.Fatalf("after a refresh the picture differs by %d", d)
	}
	b := textLikeTile(200, 300) // same number of pixels, another shape
	_ = s.Frame(b, 200, 300, false)
	drain(s)
	if d := v.worst(b, 0); d != 0 {
		t.Fatalf("after a resize the picture differs by %d", d)
	}
}

// After the direct way broke, pictures that never arrived must not hold up the next ones.
func TestPacerAfterALostRoute(t *testing.T) {
	p, now := NewPacer(), time.Now()
	for i := 0; i < 3; i++ {
		p.Ack(now, p.Sent(now, 60<<10, 0))
		now = now.Add(50 * time.Millisecond)
	}
	for i := 0; i < 40 && p.CanSend(now); i++ {
		p.Sent(now, 200<<10, 0)
	}
	if p.CanSend(now) {
		t.Fatal("the link should be full")
	}
	p.Reroute(true)
	if !p.CanSend(now) || p.InFlight() != 0 {
		t.Fatal("still waiting for lost pictures")
	}
	p.Ack(now, 5) // late news about the old ones
	if n := p.Sent(now, 1000, 0); p.InFlight() != 1 {
		t.Fatalf("picture %d, %d in flight", n, p.InFlight())
	}
}
