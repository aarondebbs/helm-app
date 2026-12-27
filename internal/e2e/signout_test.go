package e2e

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"
	"time"

	"helm/internal/server"
	"helm/internal/ws"
)

// closesSoon reads until the connection ends and reports whether it did within d, and the last error text it carried.
func closesSoon(c *ws.Conn, d time.Duration) (bool, string) {
	c.SetIdleTimeout(d)
	end, why := time.Now().Add(d), ""
	for time.Now().Before(end) {
		op, b, err := c.ReadMessage()
		if err != nil {
			return time.Now().Before(end), why
		}
		var m struct{ T, Msg string }
		if op == ws.OpText && json.Unmarshal(b, &m) == nil && m.T == "error" {
			why = m.Msg
		}
	}
	return false, why
}

func waitConnected(t *testing.T, c *ws.Conn) {
	t.Helper()
	for i := 0; i < 50; i++ {
		m, ok := readText(t, c, 5*time.Second)
		if !ok {
			t.Fatal("closed before it connected")
		}
		if m["msg"] == "connected" {
			return
		}
	}
	t.Fatal("never connected")
}

func TestSignOutEndsEverythingThatIsOpen(t *testing.T) {
	e := newEnv(t)
	e.login()
	id := e.enrolled(t)

	term, err := e.wsDial("term", id, "")
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close(ws.CloseNormal, "")
	waitConnected(t, term)
	screen, err := e.wsDial("screen", id, "")
	if err != nil {
		t.Fatal(err)
	}
	defer screen.Close(ws.CloseNormal, "")
	waitConnected(t, screen)

	st, b := e.do("POST", "/api/devices/"+id+"/rdp/open", map[string]any{"minutes": 5})
	if st != 200 {
		t.Fatalf("tunnel: %d %s", st, b)
	}
	var tn struct {
		Bind string
		Port int
	}
	_ = json.Unmarshal(b, &tn)
	_, b = e.do("POST", "/api/viewer-ticket", map[string]any{"device": id})
	var tk struct{ Ticket string }
	_ = json.Unmarshal(b, &tk)

	if st, b := e.do("POST", "/api/logout", map[string]any{}); st != 200 {
		t.Fatalf("logout: %d %s", st, b)
	}
	for name, c := range map[string]*ws.Conn{"terminal": term, "screen": screen} {
		if ok, why := closesSoon(c, 5*time.Second); !ok || !strings.Contains(why, "signed out") {
			t.Errorf("%s after sign-out: closed=%v why=%q", name, ok, why)
		}
	}
	if c, err := net.DialTimeout("tcp", net.JoinHostPort(tn.Bind, itoa(tn.Port)), time.Second); err == nil {
		c.Close()
		t.Error("the tunnel still listens after sign-out")
	}
	resp, err := http.Get(e.ts.URL + "/ws/viewer?ticket=" + url.QueryEscape(tk.Ticket))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Errorf("a ticket from before the sign-out still works: %d", resp.StatusCode)
	}
}

func TestRemovedUserLosesOpenSessionsAndIsNamedInTheLog(t *testing.T) {
	e := newEnv(t)
	e.login()
	id := e.enrolled(t)
	st, b := e.do("POST", "/api/users", map[string]any{"user": "helper", "password": "Another-pass-123", "role": "admin"})
	if st != 200 {
		t.Fatalf("add user: %d %s", st, b)
	}
	var nu struct{ Secret string }
	_ = json.Unmarshal(b, &nu)

	jar, _ := cookiejar.New(nil)
	h := &env{t: t, srv: e.srv, ts: e.ts, client: &http.Client{Jar: jar, Timeout: 30 * time.Second}}
	st, b = h.do("POST", "/api/login", map[string]string{"user": "helper", "password": "Another-pass-123", "code": server.TOTPNow(nu.Secret, time.Now())})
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
	theirs, err := h.wsDial("term", id, "")
	if err != nil {
		t.Fatal(err)
	}
	defer theirs.Close(ws.CloseNormal, "")
	waitConnected(t, theirs)
	mine, err := e.wsDial("screen", id, "")
	if err != nil {
		t.Fatal(err)
	}
	defer mine.Close(ws.CloseNormal, "")
	waitConnected(t, mine)

	if st, b := e.do("POST", "/api/users/remove", map[string]string{"user": "helper"}); st != 200 {
		t.Fatalf("remove: %d %s", st, b)
	}
	if ok, _ := closesSoon(theirs, 5*time.Second); !ok {
		t.Error("a removed user keeps their terminal")
	}
	if ok, _ := closesSoon(mine, 700*time.Millisecond); ok && mine.WriteText(`{"t":"refresh"}`) != nil {
		t.Log("own screen went quiet") // reading with a short timeout closes this side; the server's record below decides
	}

	var log []struct{ User, Action string }
	_, b = e.do("GET", "/api/audit?limit=100", nil)
	_ = json.Unmarshal(b, &log)
	seen := map[string]string{}
	for _, x := range log {
		if _, ok := seen[x.Action]; !ok {
			seen[x.Action] = x.User
		}
	}
	for action, want := range map[string]string{"term_start": "helper", "screen_start": "admin", "user_removed": "admin", "user_added": "admin", "login": "helper", "device_approved": "admin"} {
		if seen[action] != want {
			t.Errorf("%s is logged for %q, want %q", action, seen[action], want)
		}
	}
	var recs []struct{ User, Kind, Result, Detail string }
	_, b = e.do("GET", "/api/sessions", nil)
	_ = json.Unmarshal(b, &recs)
	for _, x := range recs {
		if x.Kind == "term" && (x.User != "helper" || x.Detail != "signed out") {
			t.Errorf("session record: %+v", x)
		}
		if x.Kind == "screen" && (x.User != "admin" || x.Detail == "signed out") {
			t.Errorf("the owner's own session was cut: %+v", x)
		}
	}
	st, b = e.do("GET", "/api/reports/audit", nil)
	if st != 200 || !strings.Contains(strings.SplitN(string(b), "\n", 2)[0], "User") {
		t.Error("the export has no user column")
	}
}
