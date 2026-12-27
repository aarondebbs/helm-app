package e2e

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"helm/internal/agent"
	"helm/internal/viewer"
	"helm/internal/ws"
)

// waitFor reads messages until one of the given type arrives.
func waitFor(t *testing.T, c *ws.Conn, typ string) map[string]any {
	t.Helper()
	for i := 0; i < 20; i++ {
		m, ok := readText(t, c, 5*time.Second)
		if !ok {
			break
		}
		if m["t"] == typ {
			return m
		}
		if m["t"] == "error" {
			t.Fatalf("waiting for %q: %v", typ, m["msg"])
		}
	}
	t.Fatalf("no %q message", typ)
	return nil
}

func TestConnectNowInTheBrowser(t *testing.T) {
	t.Setenv("HELM_FAKE_CONSENT", "wait")
	e := newEnv(t)
	e.login()
	id := e.enrolled(t)
	if st, _ := e.do("POST", "/api/devices/"+id+"/connect-now", map[string]any{}); st != 409 {
		t.Fatalf("connect now without a waiting session: %d", st)
	}
	c, err := e.wsDial("screen", id, "")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(ws.CloseNormal, "")
	if m := waitFor(t, c, "asking"); m["now"] != true {
		t.Fatalf("connect now is not offered: %v", m)
	}
	if st, b := e.do("POST", "/api/devices/"+id+"/connect-now", map[string]any{}); st != 200 {
		t.Fatalf("connect now: %d %s", st, b)
	}
	waitFor(t, c, "screen")
	if _, b := e.do("GET", "/api/audit", nil); !strings.Contains(string(b), "screen_without_answer") {
		t.Error("the activity log does not say that nobody was asked")
	}
}

// Closing the tab while the PC is asking frees the PC at once, so the next try is not refused.
func TestLeavingWhileThePCAsks(t *testing.T) {
	t.Setenv("HELM_FAKE_CONSENT", "wait")
	e := newEnv(t)
	e.login()
	id := e.enrolled(t)
	for i := 0; i < 3; i++ {
		var c *ws.Conn
		var err error
		for deadline := time.Now().Add(4 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			if c, err = e.wsDial("screen", id, ""); err == nil {
				break
			}
		}
		if err != nil {
			t.Fatalf("try %d: %v", i+1, err)
		}
		waitFor(t, c, "asking")
		c.Close(ws.CloseNormal, "")
		time.Sleep(300 * time.Millisecond)
	}
}

func TestAlwaysAskCannotBeSkipped(t *testing.T) {
	t.Setenv("HELM_FAKE_CONSENT", "wait")
	e := newEnv(t)
	e.login()
	e.consent = agent.ConsentAlwaysPrompt
	id := e.enrolled(t)
	c, err := e.wsDial("screen", id, "")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(ws.CloseNormal, "")
	if m := waitFor(t, c, "asking"); m["now"] != false {
		t.Fatalf("connect now is offered on a PC that always asks: %v", m)
	}
	if st, _ := e.do("POST", "/api/devices/"+id+"/connect-now", map[string]any{}); st != 403 {
		t.Fatalf("connect now on a PC that always asks: %d", st)
	}
}

// The page that opened Helm Viewer follows it: not opened yet, asking, connected.
func TestConnectNowForTheViewer(t *testing.T) {
	t.Setenv("HELM_FAKE_CONSENT", "wait")
	e := newEnv(t)
	e.login()
	id := e.enrolled(t)
	_, b := e.do("POST", "/api/viewer-ticket", map[string]any{"device": id})
	var tk struct{ Ticket string }
	_ = json.Unmarshal(b, &tk)
	type state struct {
		State, Msg string
		Now        bool
	}
	get := func() (s state) {
		_, b := e.do("GET", "/api/viewer-ticket/"+tk.Ticket, nil)
		_ = json.Unmarshal(b, &s)
		return
	}
	until := func(want string) state {
		t.Helper()
		var s state
		for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline); time.Sleep(30 * time.Millisecond) {
			if s = get(); s.State == want {
				return s
			}
		}
		t.Fatalf("state %+v, want %q", s, want)
		return s
	}
	if s := get(); s.State != "" {
		t.Fatalf("before the app opened: %+v", s)
	}
	v, err := viewer.Dial(context.Background(), viewer.Link{Server: e.ts.URL, Ticket: tk.Ticket}.WSURL(), viewer.Events{})
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = v.Run() }()
	if s := until("asking"); !s.Now {
		t.Fatal("connect now is not offered")
	}
	if st, b := e.do("POST", "/api/devices/"+id+"/connect-now", map[string]any{}); st != 200 {
		t.Fatalf("connect now: %d %s", st, b)
	}
	until("connected")
	v.Close()
	until("ended")
}
