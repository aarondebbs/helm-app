package agent

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"sync"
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
	Focus    bool // no screen: only report which app is in use (see focus.go)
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
	if !a.screenMu.TryLock() {
		return errors.New("a screen session is already running on this PC")
	}
	defer a.screenMu.Unlock()
	op := &opening{now: make(chan struct{}), stop: make(chan struct{})}
	a.opening.Store(sid, op)
	defer a.opening.Delete(sid)

	rv, err := newRendezvous()
	if err != nil {
		return err
	}
	defer rv.close()
	stop, err := launchHelper(ctx, helperLaunch{Addr: rv.ln.Addr().String(), Token: rv.token,
		Consent: a.cfg.ConsentMode, ViewOnly: args.ViewOnly})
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
	// the picture may take a shorter way when the viewer proposes one and is within reach
	mx := direct.New(ch, direct.Options{Prepare: a.allowDirect, Log: a.log.Printf,
		Changed: func(on bool) {
			if on {
				_ = hc.WriteText(`{"t":"route"}`)
			}
		},
		Lost: func() { _ = hc.WriteText(`{"t":"reset"}`) }})
	defer mx.Close()
	a.log.Printf("screen session started (viewOnly=%v)", args.ViewOnly)
	_ = hc.WriteText(`{"t":"start"}`)
	hc.SetIdleTimeout(30 * time.Second) // the helper streams or pings continuously

	done := make(chan string, 2) // why it ended
	go func() {                  // helper -> server
		for {
			op, d, err := hc.ReadMessage()
			if err != nil {
				done <- "the capture on this PC ended: " + err.Error()
				return
			}
			if err := mx.WriteMessage(op, d); err != nil {
				done <- "sending: " + err.Error()
				return
			}
		}
	}()
	go func() { // server -> helper
		for {
			op, d, err := mx.ReadMessage()
			if err != nil {
				done <- "the viewer or the server closed it: " + err.Error()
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
				done <- "the capture on this PC ended: " + err.Error()
				return
			}
		}
	}()
	why := "the agent is stopping or lost the server"
	select {
	case why = <-done:
	case <-ctx.Done():
	}
	a.log.Printf("screen session ended (%s)", why)
	return nil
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
