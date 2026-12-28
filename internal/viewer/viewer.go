// Package viewer is the platform-independent core of the Helm Viewer, the native administrator app for the remote
// screen. It speaks the same protocol as the browser console (see agent/screenproto.go): the PC streams tiles and frame
// markers, the viewer acknowledges each frame and sends input. The window, drawing and keyboard capture live in
// cmd/helm-viewer; everything that can be tested without a screen lives here.
package viewer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"net/url"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"helm/internal/agent"
	"helm/internal/direct"
	"helm/internal/proto"
	"helm/internal/ws"
)

// Link is what the console puts in a helm:// address: which server to connect to and the one-time ticket.
type Link struct {
	Server   string // https://host
	Ticket   string
	Name     string // the PC's name, for the window title
	ViewOnly bool
	Light    bool   // the console is in light mode
	Accent   string // its accent colour and the text colour that goes on it, six hex digits each, or empty
	Ink      string
}

var hex6 = regexp.MustCompile(`^[0-9a-fA-F]{6}$`)

// ParseLink reads helm://viewer?server=…&ticket=…&name=…&viewonly=1, and the console's colours in mode, accent and ink.
func ParseLink(raw string) (Link, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "helm" {
		return Link{}, errors.New("not a helm:// link")
	}
	q := u.Query()
	l := Link{Server: q.Get("server"), Ticket: q.Get("ticket"), Name: q.Get("name"), ViewOnly: q.Get("viewonly") == "1", Light: q.Get("mode") == "light"}
	if a, i := q.Get("accent"), q.Get("ink"); hex6.MatchString(a) && hex6.MatchString(i) {
		l.Accent, l.Ink = a, i
	}
	su, err := url.Parse(l.Server)
	if err != nil || (su.Scheme != "https" && su.Scheme != "http") || su.Host == "" {
		return Link{}, errors.New("the link has no valid server address")
	}
	if l.Ticket == "" {
		return Link{}, errors.New("the link has no ticket")
	}
	l.Server = su.Scheme + "://" + su.Host
	return l, nil
}

// WSURL is the viewer WebSocket address for a link.
func (l Link) WSURL() string {
	u, _ := url.Parse(l.Server)
	sch := "ws"
	if u.Scheme == "https" {
		sch = "wss"
	}
	return sch + "://" + u.Host + "/ws/viewer?ticket=" + url.QueryEscape(l.Ticket)
}

// Monitor describes one display of the PC.
type Monitor struct {
	Primary bool `json:"primary"`
	W       int  `json:"w"`
	H       int  `json:"h"`
}

// Stats are the live numbers shown in the title bar.
type Stats struct {
	FPS    float64
	KBps   float64
	Grab   float64 // ms the PC spends capturing
	Enc    float64 // ms encoding
	Target int     // frames per second the PC is aiming for
	Win    int     // pictures the PC allows in flight
	Net    int     // the connection's own delay in ms
	Cap    int     // what the connection can carry in KB per second, 0 until it has been measured
	Route  string  // see Session.Route
	Dec    float64 // ms this computer spends decoding one picture
}

// Events are the callbacks a front end provides. They are called from the reader goroutine and must not block.
type Events struct {
	Resized  func(w, h int)
	Dirty    func() // a complete frame has been drawn into the buffer
	Status   func(msg string, bad bool)
	Monitors func(list []Monitor, cur int)
	Clip     func(text string, ok bool)
	Stats    func(Stats)
	Asking   func(now bool)   // the person at the PC is being asked; now: ConnectNow may skip that
	Notice   func(msg string) // something to tell the operator, such as Ctrl+Alt+Del being forbidden on the PC
	NeedCode func()           // ConnectNow has to be confirmed with a code in the console
	Again    func(msg string) // the connection broke off and is being set up again; the picture stays as it was
	Back     func()           // it is there again
}

// link is one connection to the server.
type link struct {
	c  *ws.Conn
	mx *direct.Mux // carries the messages, over the server or directly
}

// Session is one connected remote screen.
type Session struct {
	url  string // where it was opened
	link atomic.Pointer[link]
	ev   Events

	wmu sync.Mutex // serialises writes

	// for going on after a break
	keep    string // the name the server gave this session
	away    bool   // the picture on show is from before the break
	looked  bool   // a direct way has been asked for on this connection
	tune    atomic.Pointer[[3]int]
	monitor atomic.Int32 // the one that was chosen, or -1
	quit    chan struct{}
	quitOne sync.Once

	mu sync.Mutex // guards fb
	fb *image.RGBA
	// fb holds BGRA bytes (red and blue are swapped after every tile) so Windows can paint it without a copy.

	frames, bytes int
	decNs         int64 // time spent decoding pictures since the last statistics update
	decN          int
	since         time.Time
	perf          struct {
		grab, enc        float64
		target, win, net int
		cap              int
	}
	live bool
}

// Dial opens the viewer socket. The returned session does nothing until Run is called.
func Dial(ctx context.Context, wsURL string, ev Events) (*Session, error) {
	s := &Session{url: wsURL, ev: ev, since: time.Now(), quit: make(chan struct{})}
	s.monitor.Store(-1)
	if err := s.dial(ctx, wsURL); err != nil {
		return nil, fmt.Errorf("could not connect: %w", err)
	}
	return s, nil
}

func (s *Session) dial(ctx context.Context, wsURL string) error {
	c, err := ws.Dial(ctx, wsURL, ws.DialOptions{Timeout: 20 * time.Second})
	if err != nil {
		return err
	}
	c.SetReadLimit(64 << 20)
	c.SetIdleTimeout(2 * time.Minute)
	c.KeepAlive(25 * time.Second)
	s.link.Store(&link{c, direct.New(c, direct.Options{Offer: true})})
	return nil
}

// Close ends the session.
func (s *Session) Close() {
	s.quitOne.Do(func() { close(s.quit) })
	l := s.link.Load()
	l.mx.Close()
	l.c.Close(ws.CloseNormal, "")
}

func (s *Session) closed() bool {
	select {
	case <-s.quit:
		return true
	default:
		return false
	}
}

// ConnectNow asks the server not to wait for the person at the PC.
func (s *Session) ConnectNow() {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	_ = s.link.Load().c.WriteText(`{"t":"now"}`)
}

// Direct reports whether the picture comes straight from the PC.
func (s *Session) Direct() bool { return s.link.Load().mx.Direct() }

// Route is how the picture comes: "direct" from the PC, by the "short route" over one port of the Helm server, or empty.
func (s *Session) Route() string {
	r := s.link.Load().mx.Route()
	if r == "relay" {
		return "short route"
	}
	return r
}

// Size is the PC screen size in pixels (0,0 until the PC announces it).
func (s *Session) Size() (int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fb == nil {
		return 0, 0
	}
	return s.fb.Rect.Dx(), s.fb.Rect.Dy()
}

// WithPixels calls f with the BGRA frame buffer, its width and height, while holding the lock that keeps tiles from
// being drawn into it.
func (s *Session) WithPixels(f func(pix []byte, w, h int)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fb != nil {
		f(s.fb.Pix, s.fb.Rect.Dx(), s.fb.Rect.Dy())
	}
}

func (s *Session) status(msg string, bad bool) {
	if s.ev.Status != nil {
		s.ev.Status(msg, bad)
	}
}

// ended is the last word on a session, as opposed to a connection that broke.
type ended struct{ msg string }

func (e ended) Error() string { return e.msg }

// Run shows the session until it is over and returns why. When the connection breaks it connects again by itself.
func (s *Session) Run() error {
	for {
		err := s.read()
		l := s.link.Load()
		go l.mx.Close() // a direct way that has gone silent takes a while to close
		var over ended
		var said *ws.CloseError
		switch {
		case s.closed(), errors.As(err, &over), s.keep == "":
			return err
		case errors.As(err, &said) && (said.Code == ws.CloseNormal || said.Code == proto.CloseOver):
			return err
		}
		l.c.Drop()
		s.again("The connection broke off. Reconnecting…")
		if e := s.back(); e != nil {
			return e
		}
	}
}

func (s *Session) again(msg string) {
	if s.away { // told already
		return
	}
	s.away = true
	if s.ev.Again != nil {
		s.ev.Again(msg)
	}
}

// retryEvery is the pause between two tries to get back.
var retryEvery = 2 * time.Second

// back connects again with the name of the session.
func (s *Session) back() error {
	u, err := url.Parse(s.url)
	if err != nil {
		return err
	}
	u.RawQuery = url.Values{"resume": {s.keep}}.Encode()
	for end := time.Now().Add(proto.CarryOnFor); time.Now().Before(end); {
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			select {
			case <-s.quit:
				cancel()
			case <-ctx.Done():
			}
		}()
		err = s.dial(ctx, u.String())
		cancel()
		if err == nil && s.closed() { // closed while it was connecting
			s.Close()
		}
		if s.closed() {
			return errors.New("closed")
		}
		if err == nil {
			s.looked = false
			return nil
		}
		select {
		case <-s.quit:
			return errors.New("closed")
		case <-time.After(retryEvery):
		}
	}
	return errors.New("the connection was lost and could not be set up again")
}

func (s *Session) read() error {
	l := s.link.Load()
	for {
		op, d, err := l.mx.ReadMessage()
		if err != nil {
			return err
		}
		if op == ws.OpBinary {
			s.bytes += len(d)
			if s.drawTiles(d) != nil { // damaged: ask for a whole picture
				s.Refresh()
			}
			continue
		}
		var m struct {
			T      string      `json:"t"`
			W      int         `json:"w"`
			H      int         `json:"h"`
			N      int         `json:"n"`
			Msg    string      `json:"msg"`
			OK     *bool       `json:"ok"`
			S      string      `json:"s"`
			K      string      `json:"k"`
			List   []Monitor   `json:"list"`
			Cur    int         `json:"cur"`
			Grab   float64     `json:"grab"`
			Enc    float64     `json:"enc"`
			Target int         `json:"target"`
			Win    int         `json:"win"`
			Net    int         `json:"net"`
			Cap    int         `json:"cap"`
			Now    bool        `json:"now"`
			ICE    []proto.ICE `json:"ice"`
		}
		if json.Unmarshal(d, &m) != nil {
			continue
		}
		switch m.T {
		case "screen":
			s.resize(m.W, m.H)
			if !s.looked { // the picture is there: now look for a shorter way
				s.looked = true
				go l.mx.Try()
			}
			if s.away {
				s.away = false
				if t := s.tune.Load(); t != nil {
					s.Tune(t[0], t[1], t[2])
				}
				if s.ev.Back != nil {
					s.ev.Back()
				}
			}
		case "keep":
			s.keep = m.K
			l.c.SetIdleTimeout(15 * time.Second) // this server says something every five seconds
		case "ice":
			l.mx.SetICE(m.ICE)
		case "again": // the PC's side broke; the server is opening it again
			l.mx.Reset()
			s.looked = false
			s.again(m.Msg)
		case "fr":
			s.frames++
			s.send(map[string]any{"t": "ack", "n": m.N})
			if s.ev.Dirty != nil {
				s.ev.Dirty()
			}
			s.tick()
		case "perf":
			s.perf.grab, s.perf.enc, s.perf.target, s.perf.win, s.perf.net = m.Grab, m.Enc, m.Target, m.Win, m.Net
			s.perf.cap = m.Cap
			s.tick() // also while nothing on the PC's screen moves
		case "notice":
			if s.ev.Notice != nil {
				s.ev.Notice(m.Msg)
			}
		case "monitors":
			if want := int(s.monitor.Load()); want >= 0 && want != m.Cur && want < len(m.List) { // after a break the PC shows its main one
				s.SelectMonitor(want)
			}
			if s.ev.Monitors != nil {
				s.ev.Monitors(m.List, m.Cur)
			}
		case "clip":
			if s.ev.Clip != nil {
				s.ev.Clip(m.S, m.OK != nil && *m.OK)
			}
		case "asking":
			if s.ev.Asking != nil {
				s.ev.Asking(m.Now)
			}
		case "needcode":
			if s.ev.NeedCode != nil {
				s.ev.NeedCode()
			}
		case "status":
			s.status(m.Msg, false)
		case "error":
			s.status(m.Msg, true)
			return ended{m.Msg}
		case "consent":
			if m.OK != nil && !*m.OK {
				msg := m.Msg
				if msg == "" {
					msg = "The person at the PC refused the session."
				}
				s.status(msg, true)
				return ended{msg}
			}
		}
	}
}

func (s *Session) resize(w, h int) {
	if w <= 0 || h <= 0 || w > 16384 || h > 16384 {
		return
	}
	s.mu.Lock()
	if s.fb == nil || s.fb.Rect != image.Rect(0, 0, w, h) { // after a break the old picture stays until the new one is there
		s.fb = image.NewRGBA(image.Rect(0, 0, w, h))
	}
	s.live = true
	s.mu.Unlock()
	if s.ev.Resized != nil {
		s.ev.Resized(w, h)
	}
}

func (s *Session) tick() {
	el := time.Since(s.since).Seconds()
	if el < 1 {
		return
	}
	if s.ev.Stats != nil {
		dec := 0.0
		if s.decN > 0 {
			dec = float64(s.decNs) / 1e6 / float64(s.decN)
		}
		s.ev.Stats(Stats{Route: s.Route(), Dec: dec, FPS: float64(s.frames) / el, KBps: float64(s.bytes) / 1024 / el, Grab: s.perf.grab, Enc: s.perf.enc, Target: s.perf.target, Win: s.perf.win, Net: s.perf.net, Cap: s.perf.cap})
	}
	s.frames, s.bytes, s.since = 0, 0, time.Now()
	s.decNs, s.decN = 0, 0
}

func (s *Session) drawTiles(b []byte) error {
	t0 := time.Now()
	defer func() { s.decNs += int64(time.Since(t0)); s.decN++ }()
	tiles, err := agent.DecodeTiles(b)
	if err != nil {
		return err
	}
	// Decode on all processors and without the lock, so the window can keep painting the previous picture meanwhile.
	imgs := make([]image.Image, len(tiles))
	var wg sync.WaitGroup
	sem := make(chan struct{}, runtime.NumCPU())
	for i, t := range tiles {
		if _, _, ok := t.CopySource(); ok {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			var err error
			if len(t.JPEG) > 2 && t.JPEG[0] == 0x89 {
				imgs[i], err = png.Decode(bytes.NewReader(t.JPEG))
			} else {
				imgs[i], err = jpeg.Decode(bytes.NewReader(t.JPEG))
			}
			if err != nil {
				imgs[i] = nil // one bad tile must not end the session; the next full refresh repairs it
			}
		}()
	}
	wg.Wait()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fb == nil {
		return nil
	}
	for i, t := range tiles { // in order: copies use what is on the screen before the new tiles
		if x, y, ok := t.CopySource(); ok {
			r := image.Rect(t.X, t.Y, t.X+t.W, t.Y+t.H)
			if src := image.Rect(x, y, x+t.W, y+t.H); !r.Empty() && r.In(s.fb.Rect) && src.In(s.fb.Rect) {
				agent.MovePixels(s.fb.Pix, s.fb.Stride, t.X, t.Y, x, y, t.W, t.H)
			}
			continue
		}
		img := imgs[i]
		if img == nil {
			continue
		}
		r := image.Rect(t.X, t.Y, t.X+img.Bounds().Dx(), t.Y+img.Bounds().Dy()).Intersect(s.fb.Rect)
		if r.Empty() {
			continue
		}
		draw.Draw(s.fb, r, img, img.Bounds().Min, draw.Src)
		swapRB(s.fb, r)
	}
	return nil
}

// swapRB turns the RGBA bytes draw wrote into BGRA in place, for the rectangle r.
func swapRB(m *image.RGBA, r image.Rectangle) {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		row := m.Pix[y*m.Stride+r.Min.X*4 : y*m.Stride+r.Max.X*4]
		for i := 0; i+3 < len(row); i += 4 {
			row[i], row[i+2] = row[i+2], row[i]
		}
	}
}

func (s *Session) send(v map[string]any) {
	b, _ := json.Marshal(v)
	s.wmu.Lock()
	_ = s.link.Load().mx.WriteMessage(ws.OpText, b)
	s.wmu.Unlock()
}

// ---- input and settings the front end can send ----

// Tune sets the most quality (20–90), frames per second (1–60) and the size divisor (1 full, 2 half) the PC may use.
// It also says that this viewer can copy parts of its own picture, which makes scrolling cheap.
func (s *Session) Tune(q, fps, scale int) {
	s.tune.Store(&[3]int{q, fps, scale})
	s.send(map[string]any{"t": "q", "q": q, "fps": fps, "scale": scale, "cp": true})
}

// Move, Button and Wheel use positions as fractions (0..1) of the PC screen.
func (s *Session) Move(x, y float64) { s.send(map[string]any{"t": "mm", "x": x, "y": y}) }
func (s *Session) Button(b int, down bool, x, y float64) {
	t := "mu"
	if down {
		t = "md"
	}
	s.send(map[string]any{"t": t, "b": b, "x": x, "y": y})
}
func (s *Session) Wheel(dx, dy float64) { s.send(map[string]any{"t": "wh", "dx": dx, "dy": dy}) }

// Key sends a hardware scan code exactly as pressed; ext marks the extended keys (arrows, right Ctrl, Windows key…).
func (s *Session) Key(scan int, ext, up bool) {
	m := map[string]any{"t": "ks", "sc": scan}
	if ext {
		m["ex"] = true
	}
	if up {
		m["up"] = true
	}
	s.send(m)
}

func (s *Session) Text(t string) { s.send(map[string]any{"t": "txt", "s": t}) }
func (s *Session) CtrlAltDel()   { s.send(map[string]any{"t": "cad"}) }
func (s *Session) Refresh()      { s.send(map[string]any{"t": "refresh"}) }
func (s *Session) SelectMonitor(i int) {
	s.monitor.Store(int32(i))
	s.send(map[string]any{"t": "mon", "b": i})
}
func (s *Session) ClipSet(t string) { s.send(map[string]any{"t": "clipset", "s": t}) }
func (s *Session) ClipGet()         { s.send(map[string]any{"t": "clipget"}) }
