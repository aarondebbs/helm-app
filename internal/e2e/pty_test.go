package e2e

import (
	"encoding/json"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"helm/internal/ws"
)

var resultRE = regexp.MustCompile(`RESULT=\d+ \d+/\S+/\w*`)

// On a Linux PC the terminal is a real one: interactive tools see a tty, the window size follows the browser, and
// a session that is closed ends the shell.
func TestLinuxRealTerminal(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux only")
	}
	t.Setenv("HELM_FIXTURES", "") // this test needs the agent to behave as on a real Linux PC
	e := newEnv(t)
	e.login()
	st, b := e.do("POST", "/api/tokens", map[string]any{"label": "pty", "hours": 1, "maxUses": 1})
	if st != 200 {
		t.Fatalf("token: %d %s", st, b)
	}
	var tk struct{ Token string }
	_ = json.Unmarshal(b, &tk)
	e.startAgent(t, tk.Token)
	dev := e.waitDevice(func(d devView) bool { return d.Online })
	if st, b := e.do("POST", "/api/devices/"+dev.ID+"/approve", nil); st != 200 {
		t.Fatalf("approve: %d %s", st, b)
	}
	time.Sleep(300 * time.Millisecond)

	tc, err := e.wsDial("term", dev.ID, "")
	if err != nil {
		t.Fatalf("terminal ws: %v", err)
	}
	defer tc.Close(ws.CloseNormal, "")
	send := func(v map[string]any) {
		b, _ := json.Marshal(v)
		if err := tc.WriteMessage(ws.OpText, b); err != nil {
			t.Fatal(err)
		}
	}
	var out strings.Builder
	connected, asked := false, false
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) && !resultRE.MatchString(out.String()) {
		m, ok := readText(t, tc, 5*time.Second)
		if !ok {
			break
		}
		if m["t"] == "status" && m["msg"] == "connected" {
			connected = true
		}
		if m["t"] == "error" {
			t.Fatalf("terminal error: %v", m["msg"])
		}
		if m["t"] == "out" {
			out.WriteString(m["d"].(string))
		}
		if connected && !asked {
			asked = true
			send(map[string]any{"t": "resize", "cols": 91, "rows": 27})
			time.Sleep(200 * time.Millisecond)
			// stty size only works on a real terminal; TERM is set by the agent
			send(map[string]any{"t": "in", "d": "echo RESULT=$(stty size)/$TERM/$(test -t 0 && echo tty)\n"})
		}
	}
	if !strings.Contains(out.String(), "RESULT=27 91/xterm-256color/tty") {
		t.Fatalf("not a real terminal; got %q", out.String())
	}
	// exiting the shell closes the session
	send(map[string]any{"t": "in", "d": "exit\n"})
	closed := false
	for time.Now().Before(deadline.Add(10 * time.Second)) {
		if _, ok := readText(t, tc, 3*time.Second); !ok {
			closed = true
			break
		}
	}
	if !closed {
		t.Fatal("session stayed open after the shell exited")
	}
}
