package e2e

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"helm/internal/agent"
	"helm/internal/server"
	"helm/internal/viewer"
	"helm/internal/ws"
)

// wire is a network cable between a client and the test server: it can be pulled, and it can go silent.
type wire struct {
	ln     net.Listener
	mu     sync.Mutex
	conns  map[net.Conn]bool
	down   bool
	silent atomic.Bool
}

func newWire(t *testing.T, target string) *wire {
	t.Helper()
	u, _ := url.Parse(target)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	w := &wire{ln: ln, conns: map[net.Conn]bool{}}
	t.Cleanup(func() { ln.Close(); w.pull(); w.plug() })
	go func() {
		for {
			a, err := ln.Accept()
			if err != nil {
				return
			}
			b, err := net.Dial("tcp", u.Host)
			w.mu.Lock()
			if err != nil || w.down {
				a.Close()
				if b != nil {
					b.Close()
				}
				w.mu.Unlock()
				continue
			}
			w.conns[a], w.conns[b] = true, true
			w.mu.Unlock()
			mine := !w.silent.Load() // a connection made while it is silent works, as after a change of network
			pass := func(dst, src net.Conn) {
				buf := make([]byte, 32<<10)
				for {
					n, err := src.Read(buf)
					if mine && w.silent.Load() {
						n = 0 // swallowed
					}
					if n > 0 {
						if _, werr := dst.Write(buf[:n]); werr != nil {
							err = werr
						}
					}
					if err != nil {
						if !(mine && w.silent.Load()) || err != io.EOF {
							a.Close()
							b.Close()
						}
						return
					}
				}
			}
			go pass(a, b)
			go pass(b, a)
		}
	}()
	return w
}

func (w *wire) url() string { return "http://" + w.ln.Addr().String() }

// pull breaks every connection and lets none through until plug.
func (w *wire) pull() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.down = true
	for c := range w.conns {
		if t, ok := c.(*net.TCPConn); ok {
			_ = t.SetLinger(0)
		}
		c.Close()
		delete(w.conns, c)
	}
}

func (w *wire) plug() { w.mu.Lock(); w.down = false; w.mu.Unlock() }

// watched is a Helm Viewer session that notes what happens to it.
type watched struct {
	*viewer.Session
	screens, breaks, backs, asked atomic.Int32
	frames                        atomic.Int32
	over                          chan error
}

func (e *env) watch(t *testing.T, id, server string) *watched {
	t.Helper()
	_, b := e.do("POST", "/api/viewer-ticket", map[string]any{"device": id})
	var tk struct{ Ticket string }
	_ = json.Unmarshal(b, &tk)
	w := &watched{over: make(chan error, 1)}
	s, err := viewer.Dial(context.Background(), viewer.Link{Server: server, Ticket: tk.Ticket}.WSURL(), viewer.Events{
		Resized: func(int, int) { w.screens.Add(1) },
		Dirty:   func() { w.frames.Add(1) },
		Again:   func(string) { w.breaks.Add(1) },
		Back:    func() { w.backs.Add(1) },
		Asking:  func(bool) { w.asked.Add(1) },
	})
	if err != nil {
		t.Fatal(err)
	}
	w.Session = s
	t.Cleanup(s.Close)
	go func() { w.over <- s.Run() }()
	return w
}

func until(t *testing.T, what string, d time.Duration, f func() bool) {
	t.Helper()
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if f() {
			return
		}
	}
	t.Fatalf("not within %s: %s", d, what)
}

func (w *watched) stillOpen(t *testing.T) {
	t.Helper()
	select {
	case err := <-w.over:
		t.Fatalf("the session ended: %v", err)
	default:
	}
}

func (w *watched) endsWith(t *testing.T, text string) {
	t.Helper()
	select {
	case err := <-w.over:
		if err == nil || !strings.Contains(err.Error(), text) {
			t.Fatalf("ended with %v, want %q", err, text)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("the session did not end (%q)", text)
	}
}

func sessionList(e *env) (l []struct{ Kind, Result, Detail string }) {
	_, b := e.do("GET", "/api/sessions", nil)
	_ = json.Unmarshal(b, &l)
	return
}

// The administrator's connection breaks, for a moment and for longer: the session goes on, and the person who has allowed it
// is not asked again.
func TestScreenGoesOnWhenTheViewerIsCutOff(t *testing.T) {
	t.Setenv("HELM_FAKE_CONSENT", "wait")
	e := newEnv(t)
	e.login()
	id := e.enrolled(t)
	cable := newWire(t, e.ts.URL)
	v := e.watch(t, id, cable.url())
	until(t, "asked", 5*time.Second, func() bool { return v.asked.Load() == 1 })
	if st, b := e.do("POST", "/api/devices/"+id+"/connect-now", map[string]any{}); st != 200 {
		t.Fatalf("connect now: %d %s", st, b)
	}
	until(t, "a picture", 5*time.Second, func() bool { return v.screens.Load() == 1 })
	for i := int32(1); i <= 2; i++ {
		cable.pull()
		until(t, "noticed", 5*time.Second, func() bool { return v.breaks.Load() >= i })
		time.Sleep(time.Duration(i) * 1500 * time.Millisecond)
		cable.plug()
		until(t, "a picture again", 15*time.Second, func() bool { return v.backs.Load() == i })
	}
	v.stillOpen(t)
	if v.asked.Load() != 1 {
		t.Fatal("the person was asked again")
	}
	if l := sessionList(e); len(l) != 1 || l[0].Result != "active" {
		t.Fatalf("sessions: %+v", l)
	}
	v.Close()
	until(t, "ended in the list", 5*time.Second, func() bool { l := sessionList(e); return l[0].Result == "ended" })
}

// A link that dies without a word is noticed within seconds.
func TestScreenGoesOnWhenTheLinkGoesSilent(t *testing.T) {
	e := newEnv(t)
	e.login()
	id := e.enrolled(t)
	cable := newWire(t, e.ts.URL)
	v := e.watch(t, id, cable.url())
	until(t, "a picture", 5*time.Second, func() bool { return v.screens.Load() == 1 })
	time.Sleep(300 * time.Millisecond)
	cable.silent.Store(true)
	until(t, "noticed", 18*time.Second, func() bool { return v.breaks.Load() == 1 })
	until(t, "a picture again", 10*time.Second, func() bool { return v.backs.Load() == 1 })
}

// The PC's connection breaks.
func TestScreenGoesOnWhenThePCIsCutOff(t *testing.T) {
	t.Setenv("HELM_FAKE_CONSENT", "wait")
	e := newEnv(t)
	e.login()
	cable := newWire(t, e.ts.URL)
	e.via = cable.url()
	id := e.enrolled(t)
	v := e.watch(t, id, e.ts.URL)
	until(t, "asked", 5*time.Second, func() bool { return v.asked.Load() == 1 })
	_, _ = e.do("POST", "/api/devices/"+id+"/connect-now", map[string]any{})
	until(t, "a picture", 5*time.Second, func() bool { return v.screens.Load() == 1 })
	cable.pull()
	until(t, "noticed", 5*time.Second, func() bool { return v.breaks.Load() == 1 })
	time.Sleep(time.Second)
	cable.plug()
	until(t, "a picture again", 30*time.Second, func() bool { return v.backs.Load() == 1 })
	v.stillOpen(t)
	if v.asked.Load() != 1 {
		t.Fatal("the person was asked again")
	}
}

// The capture on the PC crashes.
func TestScreenGoesOnAfterACrash(t *testing.T) {
	e := newEnv(t)
	e.login()
	id := e.enrolled(t)
	v := e.watch(t, id, e.ts.URL)
	until(t, "a picture", 5*time.Second, func() bool { return v.screens.Load() == 1 })
	v.Text("fake: crash")
	until(t, "a picture again", 10*time.Second, func() bool { return v.backs.Load() == 1 })
	for i := 0; i < 8; i++ { // but not for ever
		v.Text("fake: crash")
		time.Sleep(300 * time.Millisecond)
	}
	v.endsWith(t, "again and again")
}

// What someone ends on purpose stays ended, on whichever side.
func TestScreenEndedOnPurpose(t *testing.T) {
	e := newEnv(t)
	e.login()
	id := e.enrolled(t)
	v := e.watch(t, id, e.ts.URL)
	until(t, "a picture", 5*time.Second, func() bool { return v.screens.Load() == 1 })
	v.Text("fake: person ends")
	v.endsWith(t, "The person at the PC ended the session.")
	if v.breaks.Load() != 0 {
		t.Fatal("it tried to go on")
	}

	// the browser: closing the tab ends it too, and its name is worth nothing afterwards
	c, err := e.wsDial("screen", id, "")
	if err != nil {
		t.Fatal(err)
	}
	name := waitFor(t, c, "keep")["k"].(string)
	c.Close(ws.CloseNormal, "")
	time.Sleep(300 * time.Millisecond)
	if c, err = e.wsDial("screen", id, "&resume="+name); err != nil {
		t.Fatal(err)
	}
	if m, _ := readText(t, c, 5*time.Second); m["t"] != "error" {
		t.Fatalf("an ended session went on: %v", m)
	}
}

func (e *env) secondAdmin(t *testing.T) *env {
	t.Helper()
	const pw = "Another-pass-123"
	_, b := e.do("POST", "/api/users", map[string]any{"user": "helper", "password": pw, "role": "admin"})
	var nu struct{ Secret string }
	_ = json.Unmarshal(b, &nu)
	jar, _ := cookiejar.New(nil)
	h := &env{t: t, srv: e.srv, ts: e.ts, client: &http.Client{Jar: jar, Timeout: 30 * time.Second}}
	st, b := h.do("POST", "/api/login", map[string]string{"user": "helper", "password": pw, "code": server.TOTPNow(nu.Secret, time.Now())})
	if st != 200 {
		t.Fatalf("helper login: %d %s", st, b)
	}
	var r struct{ Csrf string }
	_ = json.Unmarshal(b, &r)
	h.csrf = r.Csrf
	u, _ := url.Parse(e.ts.URL)
	for _, c := range jar.Cookies(u) {
		h.cookie = c.Name + "=" + c.Value
	}
	return h
}

// The browser picks its session up again. Nobody else can, and signing out ends it for good.
func TestBrowserGoesOn(t *testing.T) {
	e := newEnv(t)
	e.login()
	id := e.enrolled(t)
	c, err := e.wsDial("screen", id, "")
	if err != nil {
		t.Fatal(err)
	}
	name := waitFor(t, c, "keep")["k"].(string)
	// the old connection still looks alive to the server: the new one takes over
	c2, err := e.wsDial("screen", id, "&resume="+name)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, c2, "again")
	waitFor(t, c2, "screen")
	c2.Drop()

	other := e.secondAdmin(t)
	c3, err := other.wsDial("screen", id, "&resume="+name)
	if err != nil {
		t.Fatal(err)
	}
	if m, _ := readText(t, c3, 5*time.Second); m["t"] != "error" {
		t.Fatalf("another sign-in went on with it: %v", m)
	}

	if st, _ := e.do("POST", "/api/logout", map[string]any{}); st != 200 {
		t.Fatalf("logout: %d", st)
	}
	if c3, err = other.wsDial("screen", id, "&resume="+name); err != nil {
		t.Fatal(err)
	}
	if m, _ := readText(t, c3, 5*time.Second); m["t"] != "error" {
		t.Fatalf("it went on after signing out: %v", m)
	}
	u := "ws" + strings.TrimPrefix(e.ts.URL, "http") + "/ws/viewer?resume=" + name
	c4, err := ws.Dial(context.Background(), u, ws.DialOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if m, _ := readText(t, c4, 5*time.Second); m["t"] != "error" {
		t.Fatalf("Helm Viewer went on after signing out: %v", m)
	}
}

// A PC that always asks does so again after the agent has started anew, because nothing is left of the first answer.
func TestRestartedAgentAsksAgain(t *testing.T) {
	t.Setenv("HELM_FAKE_CONSENT", "wait")
	e := newEnv(t)
	e.login()
	e.consent = agent.ConsentPromptIfPresent
	e.agentDir = t.TempDir()
	id, stop := e.enrolledAgent(t)
	v := e.watch(t, id, e.ts.URL)
	until(t, "asked", 5*time.Second, func() bool { return v.asked.Load() == 1 })
	_, _ = e.do("POST", "/api/devices/"+id+"/connect-now", map[string]any{})
	until(t, "a picture", 5*time.Second, func() bool { return v.screens.Load() == 1 })
	stop()
	until(t, "noticed", 10*time.Second, func() bool { return v.breaks.Load() == 1 })
	e.startAgent(t, "")
	until(t, "asked again", 40*time.Second, func() bool { return v.asked.Load() == 2 })
	_, _ = e.do("POST", "/api/devices/"+id+"/connect-now", map[string]any{})
	until(t, "a picture again", 10*time.Second, func() bool { return v.backs.Load() == 1 })
}

// Someone signs out or switches user: another Windows session comes to the screen, and the picture follows it.
func TestScreenFollowsTheWindowsSession(t *testing.T) {
	t.Setenv("HELM_FAKE_CONSOLE", "1")
	e := newEnv(t)
	e.login()
	id := e.enrolled(t)
	v := e.watch(t, id, e.ts.URL)
	until(t, "a picture", 5*time.Second, func() bool { return v.screens.Load() == 1 })
	t.Setenv("HELM_FAKE_CONSOLE", "2")
	until(t, "a picture of the new session", 15*time.Second, func() bool { return v.backs.Load() == 1 })
	time.Sleep(8 * time.Second)
	if v.breaks.Load() != 1 {
		t.Fatalf("%d breaks", v.breaks.Load())
	}
	v.stillOpen(t)
}
