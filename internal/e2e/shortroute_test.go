package e2e

import (
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"
)

func freeUDP(t *testing.T) int {
	t.Helper()
	c, err := net.ListenPacket("udp4", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).Port
}

// With the shorter route on, the picture goes over the one port of the server. It goes on after a break and stops being
// offered once it is switched off.
func TestScreenTakesTheShorterRoute(t *testing.T) {
	t.Setenv("HELM_ROUTE", "short")
	t.Setenv("HELM_FAKE_SCREEN", "scroll")
	e := newEnv(t)
	e.login()
	port := freeUDP(t)
	st, b := e.do("PUT", "/api/settings/short-route", map[string]any{"enabled": true, "port": port})
	var v struct {
		Running bool
		Err     string
		Lan     string
		Bytes   int64
	}
	_ = json.Unmarshal(b, &v)
	if st != 200 || !v.Running || v.Err != "" {
		t.Fatalf("%d %s", st, b)
	}
	if v.Lan == "" {
		t.Skip("this machine has no network")
	}
	id := e.enrolled(t)
	cable := newWire(t, e.ts.URL)
	w := e.watch(t, id, cable.url())
	until(t, "the shorter route", 15*time.Second, func() bool { return w.Route() == "short route" })
	n := w.frames.Load()
	until(t, "pictures over it", 10*time.Second, func() bool { w.Move(.5, float64(w.frames.Load()%9)/10); w.Refresh(); return w.frames.Load() > n+3 })
	_, b = e.do("GET", "/api/settings/short-route", nil)
	if _ = json.Unmarshal(b, &v); v.Bytes == 0 {
		t.Fatalf("nothing was passed on: %s", b)
	}
	cable.pull()
	until(t, "noticed", 5*time.Second, func() bool { return w.breaks.Load() == 1 })
	cable.plug()
	until(t, "a picture again", 15*time.Second, func() bool { return w.backs.Load() == 1 })
	until(t, "the shorter route again", 15*time.Second, func() bool { return w.Route() == "short route" })
	w.stillOpen(t)

	if st, b = e.do("PUT", "/api/settings/short-route", map[string]any{"enabled": false, "port": port}); st != 200 || strings.Contains(string(b), `"running":true`) {
		t.Fatalf("%d %s", st, b)
	}
	until(t, "back on the usual way", 20*time.Second, func() bool { return w.Route() == "" })
	n = w.frames.Load()
	until(t, "pictures the usual way", 10*time.Second, func() bool { w.Move(.5, float64(w.frames.Load()%9)/10); w.Refresh(); return w.frames.Load() > n+3 })
	w.stillOpen(t)
	c, err := net.ListenPacket("udp4", net.JoinHostPort("", itoa(port)))
	if err != nil {
		t.Fatalf("the port is still in use: %v", err)
	}
	c.Close()
}

func TestShorterRouteSettings(t *testing.T) {
	e := newEnv(t)
	e.login()
	if st, b := e.do("PUT", "/api/settings/short-route", map[string]any{"enabled": true, "address": "https://x.example"}); st != 400 {
		t.Fatalf("%d %s", st, b)
	}
	if st, b := e.do("POST", "/api/settings/short-route/check", map[string]any{}); st != 409 {
		t.Fatalf("%d %s", st, b)
	}
	taken, err := net.ListenPacket("udp4", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	st, b := e.do("PUT", "/api/settings/short-route", map[string]any{"enabled": true, "port": taken.LocalAddr().(*net.UDPAddr).Port})
	if st != 200 || !strings.Contains(string(b), "Another program may have it") {
		t.Fatalf("%d %s", st, b)
	}
}
