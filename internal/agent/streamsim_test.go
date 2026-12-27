//go:build !windows

package agent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"math/rand"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"helm/internal/ws"
)

// These tests stream a synthetic desktop through the real helper loop and a simulated slow link, and measure what the
// person watching would see: pictures per second, how old the picture is, and how much data it took.

const simW, simH = 1920, 1080

// shapedPipe copies src to dst at no more than rate bytes per second, each byte arriving delay later.
func shapedPipe(dst io.WriteCloser, src io.Reader, rate int, delay time.Duration) {
	type chunk struct {
		b  []byte
		at time.Time
	}
	q := make(chan chunk, 256) // up to 1 MB queued in the network, like a real bloated uplink
	go func() {
		defer close(q)
		free := time.Now()
		for {
			b := make([]byte, 4096)
			n, err := src.Read(b)
			if n > 0 {
				if now := time.Now(); free.Before(now) {
					free = now
				}
				free = free.Add(time.Duration(n) * time.Second / time.Duration(rate))
				q <- chunk{b[:n], free.Add(delay)}
			}
			if err != nil {
				return
			}
		}
	}()
	for c := range q {
		time.Sleep(time.Until(c.at))
		if _, err := dst.Write(c.b); err != nil {
			break
		}
	}
	dst.Close()
}

type simLink struct {
	rate int // bytes per second towards the viewer
	rtt  time.Duration
}

func shapedDial(t *testing.T, target string, l simLink) string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			a, err := ln.Accept()
			if err != nil {
				return
			}
			b, err := net.Dial("tcp", target)
			if err != nil {
				a.Close()
				return
			}
			_ = a.(*net.TCPConn).SetReadBuffer(16 << 10)
			go shapedPipe(b, a, l.rate, l.rtt/2)
			go shapedPipe(a, b, 10<<20, l.rtt/2)
		}
	}()
	return ln.Addr().String()
}

// scene draws the desktop as it looks t after the start of the session.
type scene func(pix []byte, t time.Duration)

func loadBGRA(t *testing.T, name string) (pix []byte, w, h int) {
	f, err := os.Open("../../docs/img/" + name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	src, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	b := src.Bounds()
	m := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(m, m.Rect, src, b.Min, draw.Src)
	for i := 0; i < len(m.Pix); i += 4 {
		m.Pix[i], m.Pix[i+2] = m.Pix[i+2], m.Pix[i]
	}
	return m.Pix, b.Dx(), b.Dy()
}

// tallPage is a long document made from real console screenshots, simW pixels wide.
func tallPage(t *testing.T) (pix []byte, h int) {
	for _, n := range []string{"pcs.png", "plans.png", "home.png", "security.png", "pc-detail.png"} {
		p, w, ph := loadBGRA(t, n)
		out := make([]byte, simW*ph*4)
		for y := 0; y < ph; y++ {
			for x := 0; x < simW; x += w {
				copy(out[(y*simW+x)*4:(y*simW+simW)*4], p[y*w*4:(y+1)*w*4])
			}
		}
		pix = append(pix, out...)
		h += ph
	}
	return pix, h
}

func photo(seed int64) []byte { // smooth colour with noise: photograph-like for JPEG
	r := rand.New(rand.NewSource(seed))
	pix := make([]byte, simW*simH*4)
	a, b := r.Intn(200)+20, r.Intn(200)+20
	for y := 0; y < simH; y++ {
		for x := 0; x < simW; x++ {
			i := (y*simW + x) * 4
			n := r.Intn(14)
			pix[i], pix[i+1], pix[i+2], pix[i+3] = byte((x*a/simW+y/8)&127+n), byte((y*b/simH+x/16)&127+n), byte(((x+y)/12)&127+n), 255
		}
	}
	return pix
}

func fill(pix []byte, x, y, w, h int, c [3]byte) {
	for yy := y; yy < y+h; yy++ {
		for i := (yy*simW + x) * 4; i < (yy*simW+x+w)*4; i += 4 {
			pix[i], pix[i+1], pix[i+2], pix[i+3] = c[0], c[1], c[2], 255
		}
	}
}

// stamp writes the time as 24 black or white blocks in the corner, so the receiver can tell how old its picture is.
func stamp(pix []byte, t time.Duration) {
	ms := uint32(t / time.Millisecond)
	for b := 0; b < 24; b++ {
		c := [3]byte{}
		if ms>>b&1 == 1 {
			c = [3]byte{255, 255, 255}
		}
		fill(pix, b*4, 0, 4, 4, c)
	}
}

func readStamp(m *image.RGBA) time.Duration {
	var ms uint32
	for b := 0; b < 24; b++ {
		if m.Pix[m.PixOffset(b*4+1, 1)] > 127 {
			ms |= 1 << b
		}
	}
	return time.Duration(ms) * time.Millisecond
}

type simResult struct {
	frames   int
	bytes    int
	secs     float64
	ages     []float64 // ms
	worstGap time.Duration
	wrong    int // pixels far from the source after the picture has been still
}

func (r simResult) String() string {
	sort.Float64s(r.ages)
	p := func(q float64) float64 {
		if len(r.ages) == 0 {
			return -1
		}
		return r.ages[int(q*float64(len(r.ages)-1))]
	}
	return fmt.Sprintf("%5.1f fps  %5.0f KB/s  picture age median %4.0f ms, p95 %5.0f ms  longest freeze %4d ms", float64(r.frames)/r.secs, float64(r.bytes)/1024/r.secs, p(.5), p(.95), r.worstGap.Milliseconds())
}

// simulate runs one session for dur, then leaves the picture still for settle and compares what arrived with the source.
func simulate(t *testing.T, sc scene, l simLink, fps int, dur, settle time.Duration) simResult {
	conns := make(chan *ws.Conn, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := ws.Upgrade(w, r, nil)
		if err == nil {
			conns <- c
			<-c.Done()
		}
	}))
	defer srv.Close()
	addr := shapedDial(t, strings.TrimPrefix(srv.URL, "http://"), l)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	hc, err := ws.Dial(ctx, "ws://"+addr+"/", ws.DialOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer hc.Close(ws.CloseNormal, "")
	vc := <-conns
	vc.SetReadLimit(64 << 20)

	// a stand-in for HelmIO: answers every "cap" with the scene as it looks now
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	mio := &macIO{in: inW, out: bufio.NewReaderSize(outR, 1<<20), frame: make(chan macFrame, 1), check: make(chan [2]bool, 1), errs: make(chan string, 4)}
	go mio.read()
	start := time.Now()
	last := make([]byte, simW*simH*4)
	go func() {
		s := bufio.NewScanner(inR)
		for s.Scan() {
			if !strings.HasPrefix(s.Text(), "cap") {
				continue
			}
			at := min(time.Since(start), dur)
			sc(last, at)
			stamp(last, at)
			var h [9]byte
			h[0] = 'F'
			binary.BigEndian.PutUint32(h[1:], simW)
			binary.BigEndian.PutUint32(h[5:], simH)
			_, _ = outW.Write(h[:])
			if _, err := outW.Write(last); err != nil {
				return
			}
		}
	}()
	in := make(chan InputMsg, 256)
	go func() {
		defer cancel()
		for {
			_, d, err := hc.ReadMessage()
			if err != nil {
				return
			}
			var m InputMsg
			if json.Unmarshal(d, &m) == nil {
				in <- m
			}
		}
	}()
	loopDone := make(chan struct{})
	go func() { defer close(loopDone); simLoop(ctx, hc, mio, in) }()
	defer func() { cancel(); inW.Close(); outR.Close(); hc.Close(ws.CloseNormal, ""); <-loopDone }()

	fb := image.NewRGBA(image.Rect(0, 0, simW, simH)) // BGRA is kept as RGBA here
	var res simResult
	var mu sync.Mutex
	go func() {
		first := true
		lastFr := time.Now()
		for {
			op, d, err := vc.ReadMessage()
			if err != nil {
				return
			}
			mu.Lock()
			if op == ws.OpBinary {
				res.bytes += len(d)
				tiles, err := DecodeTiles(d)
				if err != nil {
					t.Error(err)
				}
				simDraw(fb, tiles)
				mu.Unlock()
				continue
			}
			var m struct {
				T string
				N int
			}
			_ = json.Unmarshal(d, &m)
			if m.T == "screen" && first {
				first = false
				_ = vc.WriteText(fmt.Sprintf(`{"t":"q","q":60,"fps":%d,"scale":1,"cp":true}`, fps))
			}
			if m.T == "fr" {
				_ = vc.WriteText(fmt.Sprintf(`{"t":"ack","n":%d}`, m.N))
				now := time.Now()
				if el := now.Sub(start); el < dur {
					res.frames++
					res.ages = append(res.ages, float64((el-readStamp(fb))/time.Millisecond))
					res.worstGap = max(res.worstGap, now.Sub(lastFr))
				}
				lastFr = now
			}
			mu.Unlock()
		}
	}()
	time.Sleep(dur)
	mu.Lock()
	res.secs = dur.Seconds()
	out := res
	mu.Unlock()
	if settle > 0 {
		time.Sleep(settle)
		mu.Lock()
		want := make([]byte, len(last))
		sc(want, dur)
		stamp(want, dur)
		for i := range want {
			if i&3 == 3 {
				continue
			}
			got := fb.Pix[i&^3+2-i&3]
			if d := int(got) - int(want[i]); d > 40 || d < -40 {
				out.wrong++
			}
		}
		mu.Unlock()
	}
	return out
}

func simDraw(fb *image.RGBA, tiles []Tile) {
	for _, t := range tiles {
		if sx, sy, ok := t.CopySource(); ok {
			MovePixels(fb.Pix, fb.Stride, t.X, t.Y, sx, sy, t.W, t.H)
			continue
		}
		var img image.Image
		var err error
		if t.JPEG[0] == 0x89 {
			img, err = png.Decode(bytes.NewReader(t.JPEG))
		} else {
			img, err = jpeg.Decode(bytes.NewReader(t.JPEG))
		}
		if err == nil {
			draw.Draw(fb, image.Rect(t.X, t.Y, t.X+t.W, t.Y+t.H), img, image.Point{}, draw.Src)
		}
	}
}

func simScenes(t *testing.T) map[string]scene {
	page, ph := tallPage(t)
	photos := [][]byte{photo(1), photo(2), photo(3)}
	static := func(pix []byte) { copy(pix, page[:len(pix)]) }
	return map[string]scene{
		"typing": func(pix []byte, t time.Duration) {
			static(pix)
			for i := 0; i < int(t/(70*time.Millisecond)); i++ {
				x, y := 300+i%80*11, 400+i/80*22
				fill(pix, x, y, 7, 2+i%5*2, [3]byte{230, 230, 230})
				fill(pix, x, y, 2, 13, [3]byte{230, 230, 230})
			}
		},
		"scrolling": func(pix []byte, t time.Duration) {
			// three wheel notches a second, each a smooth 120 pixel glide, under a fixed header
			n := t / (300 * time.Millisecond)
			part := float64(t%(300*time.Millisecond)) / float64(300*time.Millisecond)
			off := (int(n)*120 + int(min(1, part*2)*120)) % (ph - simH)
			copy(pix, page[off*simW*4:])
			fill(pix, 0, 0, simW, 60, [3]byte{60, 40, 30})
		},
		"switching windows": func(pix []byte, t time.Duration) {
			switch n := int(t / (2 * time.Second)); n % 2 {
			case 0:
				copy(pix, photos[n/2%3])
			default:
				copy(pix, page[(n*300)*simW*4:])
			}
			fill(pix, 900, 500, 4+int(t/(100*time.Millisecond))%20*8, 12, [3]byte{0, 0, 255})
		},
		"video": func(pix []byte, t time.Duration) {
			static(pix)
			f := int(t / (33 * time.Millisecond))
			for y := 0; y < 480; y++ {
				o := ((y*2+f*3)%simH*simW + f*5%800) * 4
				copy(pix[((300+y)*simW+500)*4:((300+y)*simW+500+854)*4], photos[0][o:])
			}
		},
	}
}

// TestStreamReport prints the numbers for every scene and link. Run it with HELM_SIM=1 when changing the stream.
func TestStreamReport(t *testing.T) {
	if os.Getenv("HELM_SIM") == "" {
		t.Skip("set HELM_SIM=1 to run, and HELM_SIM_LINK to pick a link by the start of its name")
	}
	links := []struct {
		name string
		l    simLink
	}{
		{"450 KB/s, 225 ms", simLink{450 << 10, 225 * time.Millisecond}},
		{"2 MB/s, 60 ms", simLink{2 << 20, 60 * time.Millisecond}},
		{"130 KB/s, 300 ms", simLink{130 << 10, 300 * time.Millisecond}},
	}
	sc := simScenes(t)
	for _, l := range links {
		if only := os.Getenv("HELM_SIM_LINK"); only != "" && !strings.HasPrefix(l.name, only) {
			continue
		}
		for _, name := range []string{"typing", "scrolling", "switching windows", "video"} {
			r := simulate(t, sc[name], l.l, 60, 8*time.Second, 3*time.Second)
			fmt.Printf("%-18s %-18s %s  wrong %d\n", l.name, name, r, r.wrong)
		}
	}
}
