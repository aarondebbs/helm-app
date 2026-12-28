package agent

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"helm/internal/direct"
	"helm/internal/proto"
	"helm/internal/ws"
)

// helperLaunch describes how to start the screen helper process.
type helperLaunch struct {
	Addr     string // 127.0.0.1:port of the rendezvous listener
	Token    string
	Consent  string
	ViewOnly bool
	Focus    bool   // no screen: only report which app is in use (see focus.go)
	Crash    string // file for the last words of a helper that crashes (Windows)
}

// rendezvous is a one-shot loopback listener the helper connects back to.
type rendezvous struct {
	ln    net.Listener
	srv   *http.Server
	token string
	conn  chan *ws.Conn
}

func newRendezvous() (*rendezvous, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	var tb [24]byte
	_, _ = rand.Read(tb[:])
	r := &rendezvous{ln: ln, token: hex.EncodeToString(tb[:]), conn: make(chan *ws.Conn, 1)}
	mux := http.NewServeMux()
	mux.HandleFunc("/helper", func(w http.ResponseWriter, req *http.Request) {
		if subtle.ConstantTimeCompare([]byte(req.Header.Get("X-Helm-Token")), []byte(r.token)) != 1 {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		c, err := ws.Upgrade(w, req, nil)
		if err != nil {
			return
		}
		c.SetReadLimit(16 << 20)
		select {
		case r.conn <- c:
		default:
			c.Close(ws.ClosePolicy, "already connected")
		}
	})
	r.srv = &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = r.srv.Serve(ln) }()
	return r, nil
}

func (r *rendezvous) close() {
	_ = r.srv.Close()
	_ = r.ln.Close()
}

// opening is a screen session that has not started yet: what the administrator decides meanwhile.
type opening struct {
	now, stop chan struct{}
	n, s      sync.Once
}

func (o *opening) tell(t string) {
	if t == proto.TOpenNow {
		o.n.Do(func() { close(o.now) })
	} else {
		o.s.Do(func() { close(o.stop) })
	}
}

var errGaveUp = errors.New("the request was cancelled in the console")

// idleAfter is how long nobody may have touched the mouse or keyboard before the PC counts as not in use, so that a session
// starts without asking (consent mode prompt_if_present only).
const idleAfter = 5 * time.Minute

// helperSignals reads what the service tells the helper until the session starts: "now" (stop asking) and "start".
type helperSignals struct {
	now, start chan struct{}
	gone       chan struct{} // the service has ended the request
}

func readSignals(c *ws.Conn) helperSignals {
	s := helperSignals{now: make(chan struct{}), start: make(chan struct{}), gone: make(chan struct{})}
	go func() {
		asked := false
		for {
			op, d, err := c.ReadMessage()
			if err != nil {
				close(s.gone)
				return
			}
			var m struct {
				T string `json:"t"`
			}
			if op != ws.OpText || json.Unmarshal(d, &m) != nil {
				continue
			}
			switch {
			case m.T == "now" && !asked:
				asked = true
				close(s.now)
			case m.T == "start":
				close(s.start)
				return // from here on the session reads
			}
		}
	}()
	return s
}

// openScreen runs a remote screen session: it starts a helper inside the
// interactive session, waits for consent (when required), then bridges the
// helper's frames to the server channel.
func (a *Agent) openScreen(ctx context.Context, sid string, args proto.OpenArgs) error {
	consent := a.cfg.ConsentMode
	if mine, ask := a.kept.takeOver(args, consent); mine {
		if !a.lockScreen(15 * time.Second) { // the old one is on its way out
			return errors.New("the previous screen session on this PC has not ended yet")
		}
		if !ask {
			consent = ConsentUnattended
		}
	} else if !a.screenMu.TryLock() {
		return errors.New("a screen session is already running on this PC")
	}
	defer a.screenMu.Unlock()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	op := &opening{now: make(chan struct{}), stop: make(chan struct{})}
	a.opening.Store(sid, op)
	defer a.opening.Delete(sid)

	rv, err := newRendezvous()
	if err != nil {
		return err
	}
	defer rv.close()
	crash := filepath.Join(a.cfg.DataDir, "screen-crash.txt")
	_ = os.Remove(crash)
	console, hasConsole := consoleSessionID()
	stop, err := launchHelper(ctx, helperLaunch{Addr: rv.ln.Addr().String(), Token: rv.token,
		Consent: consent, ViewOnly: args.ViewOnly, Crash: crash})
	if err != nil {
		return err
	}
	defer stop()

	var hc *ws.Conn
	select {
	case hc = <-rv.conn:
	case <-time.After(30 * time.Second):
		return errors.New("the screen helper did not start (is anyone logged on or the sign-in screen showing?)")
	case <-op.stop:
		return errGaveUp
	case <-ctx.Done():
		return ctx.Err()
	}
	defer hc.Close(ws.CloseNormal, "")

	// Wait for the consent decision (the helper shows the prompt if needed).
	// Meanwhile the administrator can decide not to wait, unless this PC was set up to always ask, or give up.
	hc.SetIdleTimeout(90 * time.Second)
	mayskip := a.cfg.ConsentMode != ConsentAlwaysPrompt
	decided := make(chan struct{})
	defer sync.OnceFunc(func() { close(decided) })()
	go func() {
		now := op.now
		if !mayskip {
			now = nil
		}
		for {
			select {
			case <-now:
				a.log.Printf("the administrator connects without waiting for an answer")
				_ = hc.WriteText(`{"t":"now"}`)
				now = nil
			case <-op.stop:
				hc.Close(ws.CloseNormal, "")
				return
			case <-decided:
				return
			}
		}
	}()
	for {
		kind, msg, err := hc.ReadMessage()
		if err != nil {
			select {
			case <-op.stop:
				return errGaveUp
			default:
			}
			return errors.New("the screen helper stopped unexpectedly")
		}
		if kind != ws.OpText {
			continue
		}
		var m struct {
			T   string `json:"t"`
			OK  bool   `json:"ok"`
			Msg string `json:"msg"`
		}
		if json.Unmarshal(msg, &m) != nil {
			continue
		}
		if m.T == "error" {
			return errors.New(m.Msg)
		}
		if m.T == "asking" {
			f := proto.Frame{T: proto.TOpenWait, SID: sid}
			if mayskip {
				f.Msg = "now"
			}
			a.sendFrame(f)
			continue
		}
		if m.T != "consent" {
			continue
		}
		if !m.OK {
			if m.Msg == "" {
				m.Msg = "the person at the PC declined the request"
			}
			return errors.New(m.Msg)
		}
		break
	}

	ch, err := a.dialChannel(ctx, sid)
	if err != nil {
		return err
	}
	defer ch.Close(ws.CloseNormal, "")
	if args.Keep != "" { // this server says something every few seconds
		ch.SetIdleTimeout(45 * time.Second)
	}
	// the picture may take a shorter way when the viewer proposes one and is within reach
	mx := direct.New(ch, direct.Options{ICE: args.ICE, Prepare: a.allowDirect, Log: a.log.Printf,
		Changed: func(on bool) {
			if on {
				_ = hc.WriteText(`{"t":"route"}`)
			}
		},
		Lost: func() { _ = hc.WriteText(`{"t":"reset"}`) }})
	defer mx.Close()
	a.log.Printf("screen session started (viewOnly=%v)", args.ViewOnly)
	keep := a.kept.begin(args, cancel)
	defer keep.pause()
	_ = hc.WriteText(`{"t":"start"}`)
	hc.SetIdleTimeout(30 * time.Second) // the helper streams or pings continuously

	done := make(chan screenEnd, 4)
	var heard atomic.Int64 // when the helper last sent something
	heard.Store(time.Now().UnixNano())
	go func() { // helper -> server
		for {
			op, d, err := hc.ReadMessage()
			var ce *ws.CloseError
			if errors.As(err, &ce) && ce.Reason == endedByPerson {
				done <- screenEnd{proto.CloseOver, "The person at the PC ended the session."}
				return
			}
			if err != nil {
				why := "the capture on this PC ended: " + err.Error()
				if b, e := os.ReadFile(crash); e == nil && len(b) > 0 {
					a.log.Printf("the screen helper crashed: %s", b[:min(len(b), 2000)])
				}
				done <- screenEnd{proto.CloseCarryOn, why}
				return
			}
			heard.Store(time.Now().UnixNano())
			if op == ws.OpText {
				if msg := helperError(d); msg != "" {
					done <- screenEnd{proto.CloseCarryOn, msg}
					return
				}
			}
			if err := mx.WriteMessage(op, d); err != nil {
				done <- screenEnd{ws.CloseNormal, "sending: " + err.Error()}
				return
			}
		}
	}()
	go func() { // server -> helper
		for {
			op, d, err := mx.ReadMessage()
			if err != nil {
				var ce *ws.CloseError
				if errors.As(err, &ce) && ce.Code == proto.CloseOver {
					keep.forget()
				}
				done <- screenEnd{ws.CloseNormal, "the viewer or the server closed it: " + err.Error()}
				return
			}
			if op != ws.OpText {
				continue
			}
			if args.ViewOnly && !viewOnlyMsg(d) {
				continue
			}
			if isCAD(d) { // Ctrl+Alt+Del can only be raised by the service
				go func() {
					defer func() { _ = recover() }() // whatever Windows does, the agent stays
					if err := sendSAS(); err != nil {
						a.log.Printf("ctrl+alt+del: %v", err)
						b, _ := json.Marshal(map[string]string{"t": "notice", "msg": "Ctrl+Alt+Del did not work: " + err.Error()})
						_ = mx.WriteMessage(ws.OpText, b)
						return
					}
					a.log.Printf("ctrl+alt+del pressed")
				}()
				continue
			}
			if err := hc.WriteMessage(ws.OpText, d); err != nil {
				select { // the reader knows more about why
				case <-time.After(time.Second):
				case <-ctx.Done():
				}
				done <- screenEnd{proto.CloseCarryOn, "the capture on this PC ended: " + err.Error()}
				return
			}
		}
	}()
	// The helper stays in the Windows session it was started in. When another one comes to the screen (someone signed out or
	// switched user) and the old one has gone quiet, a new helper has to take over there.
	look := time.NewTicker(2 * time.Second)
	defer look.Stop()
	end := screenEnd{proto.CloseCarryOn, "the agent is stopping"}
wait:
	for {
		select {
		case end = <-done:
			break wait
		case <-ctx.Done():
			if keep.replaced() {
				end = screenEnd{ws.CloseNormal, "carried on by a new connection"}
			}
			break wait
		case <-look.C:
			id, ok := consoleSessionID()
			if ok && hasConsole && id != console && time.Since(time.Unix(0, heard.Load())) > 5*time.Second {
				end = screenEnd{proto.CloseCarryOn, "another Windows session came to the screen"}
				break wait
			}
		}
	}
	if end.code == proto.CloseOver {
		keep.forget()
	}
	ch.Close(end.code, end.why)
	a.log.Printf("screen session ended (%s)", end.why)
	return nil
}

// endedByPerson is what the helper says when someone clicks the banner on the PC.
const endedByPerson = "ended by the person at the PC"

// screenEnd is why a session ended, and the code its channel is closed with.
type screenEnd struct {
	code int
	why  string
}

func helperError(d []byte) string {
	if len(d) > 4096 || !bytes.Contains(d, []byte(`"error"`)) {
		return ""
	}
	var m struct{ T, Msg string }
	if json.Unmarshal(d, &m) != nil || m.T != "error" {
		return ""
	}
	return m.Msg
}

var whoIsHere = loggedOnUser // for tests

// keptScreen remembers the last remote screen, so that it can go on after a break without asking the person at the PC again.
// The server names the session with a secret; only that name carries it on, and only for a short while.
type keptScreen struct {
	mu       sync.Mutex
	name     string
	user     string // who was signed in at the PC
	viewOnly bool
	ended    time.Time // zero while it runs
	cancel   func()
	n        int // counts the sessions, so that an old one does not touch what a newer one has set
	gone     int // the session that a newer one has pushed aside
}

// takeOver says whether args name the kept session (it is then stopped if it still runs), and whether the person has to be
// asked again after all: someone else sits there now, or it was longer ago.
func (k *keptScreen) takeOver(args proto.OpenArgs, consent string) (mine, ask bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if args.Keep == "" || subtle.ConstantTimeCompare([]byte(args.Keep), []byte(k.name)) != 1 {
		return false, true
	}
	if k.cancel != nil {
		k.gone = k.n
		k.cancel()
	}
	user, _ := whoIsHere()
	other := user != k.user && (consent == ConsentAlwaysPrompt || user != "" && k.user != "")
	late := !k.ended.IsZero() && time.Since(k.ended) > proto.CarryOnFor
	return true, other || late || k.viewOnly && !args.ViewOnly
}

type keptRun struct {
	k *keptScreen
	n int
}

// begin notes that a session has started, with the consent it needed.
func (k *keptScreen) begin(args proto.OpenArgs, cancel func()) keptRun {
	user, _ := whoIsHere()
	k.mu.Lock()
	defer k.mu.Unlock()
	k.n++
	k.name, k.user, k.viewOnly, k.ended, k.cancel = args.Keep, user, args.ViewOnly, time.Time{}, cancel
	return keptRun{k, k.n}
}

func (r keptRun) pause() {
	r.k.mu.Lock()
	defer r.k.mu.Unlock()
	if r.k.n == r.n {
		r.k.ended, r.k.cancel = time.Now(), nil
	}
}

func (r keptRun) forget() {
	r.k.mu.Lock()
	defer r.k.mu.Unlock()
	if r.k.n == r.n {
		r.k.name = ""
	}
}

func (r keptRun) replaced() bool {
	r.k.mu.Lock()
	defer r.k.mu.Unlock()
	return r.k.gone == r.n
}

func (a *Agent) lockScreen(wait time.Duration) bool {
	for end := time.Now().Add(wait); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if a.screenMu.TryLock() {
			return true
		}
	}
	return false
}

// screenInUse is true while a remote screen is open, or has just broken and may go on.
func (a *Agent) screenInUse() bool {
	if !a.screenMu.TryLock() {
		return true
	}
	a.screenMu.Unlock()
	a.kept.mu.Lock()
	defer a.kept.mu.Unlock()
	return a.kept.name != "" && time.Since(a.kept.ended) < proto.CarryOnFor
}

// waitForScreen holds back something that would end a remote screen until none is open.
func (a *Agent) waitForScreen(ctx context.Context) {
	for a.screenInUse() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(30 * time.Second):
		}
	}
}

func viewOnlyMsg(d []byte) bool {
	var m struct {
		T string `json:"t"`
	}
	return json.Unmarshal(d, &m) == nil && (m.T == "q" || m.T == "refresh" || m.T == "mon" || m.T == "ack" || m.T == "route" || m.T == "reset")
}

func isCAD(d []byte) bool {
	var m struct {
		T string `json:"t"`
	}
	return json.Unmarshal(d, &m) == nil && m.T == "cad"
}
