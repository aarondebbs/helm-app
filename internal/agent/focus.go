package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"
	"unicode"

	"helm/internal/ws"
)

// The app in use on the PC, for the status bar on the PC's page in the console. It is looked up only while somebody has that
// page open. Only the app is named: the title of a window can hold a document or the subject of an e-mail, so titles never
// leave the PC. Nothing is stored.

// Focus is what is in use at the screen.
type Focus struct {
	App    string `json:"app"`              // empty: no window is active
	Secure bool   `json:"secure,omitempty"` // the sign-in or lock screen, or a security question
}

const (
	focusEvery = 500 * time.Millisecond // how often the PC looks
	focusKeep  = 15 * time.Second       // how long it goes on after the last question from the console
)

// focusWatch keeps a small helper in the signed-in session, where windows can be seen, for as long as the console asks.
type focusWatch struct {
	mu      sync.Mutex
	asked   time.Time
	running *focusRun
}

type focusRun struct {
	known chan struct{} // closed when cur or err is there
	once  sync.Once
	cur   Focus // guarded by focusWatch.mu
	err   error
}

// get returns what is in use now. The first call starts the helper and waits for it.
func (w *focusWatch) get(ctx context.Context) (Focus, error) {
	w.mu.Lock()
	w.asked = time.Now()
	r := w.running
	if r == nil {
		r = &focusRun{known: make(chan struct{})}
		w.running = r
		go w.run(r)
	}
	w.mu.Unlock()
	select {
	case <-r.known:
	case <-ctx.Done():
		return Focus{}, ctx.Err()
	case <-time.After(10 * time.Second):
		return Focus{}, errors.New("the PC did not say which app is in use")
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return r.cur, r.err
}

func (w *focusWatch) run(r *focusRun) {
	err := w.follow(r)
	w.mu.Lock()
	r.err = err // for a question that is still waiting
	w.running = nil
	w.mu.Unlock()
	r.once.Do(func() { close(r.known) })
}

// follow runs one helper until nobody asks any more, the helper ends or somebody else signs in at the screen.
func (w *focusWatch) follow(r *focusRun) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	session, _ := consoleSessionID()
	rv, err := newRendezvous()
	if err != nil {
		return err
	}
	defer rv.close()
	stop, err := launchHelper(ctx, helperLaunch{Addr: rv.ln.Addr().String(), Token: rv.token, Focus: true})
	if err != nil {
		return err
	}
	defer stop()
	var c *ws.Conn
	select {
	case c = <-rv.conn:
	case <-time.After(8 * time.Second):
		return errors.New("the helper did not start")
	}
	defer c.Close(ws.CloseNormal, "")
	gone := make(chan struct{})
	go func() {
		defer close(gone)
		for {
			_, d, err := c.ReadMessage()
			if err != nil {
				return
			}
			var f Focus
			if json.Unmarshal(d, &f) != nil {
				continue
			}
			w.mu.Lock()
			r.cur = f
			w.mu.Unlock()
			r.once.Do(func() { close(r.known) })
		}
	}()
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-gone:
			return errors.New("the helper ended")
		case <-t.C:
			w.mu.Lock()
			quiet := time.Since(w.asked) > focusKeep
			w.mu.Unlock()
			if now, _ := consoleSessionID(); quiet || now != session {
				return nil
			}
		}
	}
}

// tellFocus is the helper's side: it reports what look sees, whenever that changes, until the service hangs up.
func tellFocus(c *ws.Conn, look func() (Focus, bool)) {
	gone := make(chan struct{})
	go func() {
		defer close(gone)
		for {
			if _, _, err := c.ReadMessage(); err != nil {
				return
			}
		}
	}()
	var last Focus
	for said := false; ; {
		if f, ok := look(); ok && (!said || f != last) {
			if sendJSON(c, f) != nil {
				return
			}
			said, last = true, f
		}
		select {
		case <-gone:
			return
		case <-time.After(focusEvery):
		}
	}
}

func (a *Agent) cmdFocus(ctx context.Context, _ *cmdCtx) (any, error) {
	return a.focusNow(ctx)
}

// oneLine drops control characters and invisible direction marks, joins white space and keeps at most n characters.
func oneLine(s string, n int) string {
	s = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r), unicode.Is(unicode.Bidi_Control, r), r == 0x200B, r == 0xFEFF, r == unicode.ReplacementChar:
			return -1
		}
		return r
	}, s)), " ")
	if r := []rune(s); len(r) > n {
		s = strings.TrimSpace(string(r[:n-1])) + "…"
	}
	return s
}
