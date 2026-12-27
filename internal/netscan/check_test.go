package netscan

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

func TestCheck(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	open := ln.Addr().(*net.TCPAddr).Port
	ln2, _ := net.Listen("tcp", "127.0.0.1:0")
	closed := ln2.Addr().(*net.TCPAddr).Port
	ln2.Close()
	page := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		code, _ := strconv.Atoi(r.URL.Path[1:])
		w.WriteHeader(code)
	}))
	defer page.Close()
	ts := []Target{
		{ID: "port", Kind: "port", Host: "127.0.0.1", Port: open},
		{ID: "closed", Kind: "port", Host: "127.0.0.1", Port: closed},
		{ID: "any", Kind: "any", Host: "127.0.0.1"},
		{ID: "nobody", Kind: "any", Host: "240.0.0.1"},
		{ID: "name", Kind: "any", Host: "no-such-host.invalid"},
		{ID: "page", Kind: "web", URL: page.URL + "/401"}, // asks to sign in: it works
		{ID: "broken", Kind: "web", URL: page.URL + "/503"},
		{ID: "bad", Kind: "any", Host: "-c 5"},
	}
	if checkPort(context.Background(), "240.0.0.1", 80, true) == nil { // a sandbox whose network answers for everybody
		ts = append(ts[:3], ts[4:]...)
	}
	want := map[string]bool{"port": true, "any": true, "page": true}
	start := time.Now()
	for _, r := range Check(context.Background(), ts) {
		if r.Up != want[r.ID] || (r.Err == "") != r.Up {
			t.Errorf("%+v", r)
		}
	}
	if d := time.Since(start); d > 12*time.Second {
		t.Errorf("took %s", d)
	}
}

func TestValidTarget(t *testing.T) {
	for _, bad := range []Target{{Kind: "any"}, {Kind: "any", Host: "a b"}, {Kind: "any", Host: "-n"}, {Kind: "any", Host: "http://x"}, {Kind: "port", Host: "x", Port: 0}, {Kind: "port", Host: "x", Port: 70000},
		{Kind: "web", URL: "file:///etc/passwd"}, {Kind: "web", URL: "http://u:p@x/"}, {Kind: "web"}, {Kind: "x", Host: "a"}} {
		if ValidTarget(bad) == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	for _, ok := range []Target{{Kind: "any", Host: "192.168.1.1"}, {Kind: "any", Host: "fe80::1"}, {Kind: "port", Host: "nas.local", Port: 445}, {Kind: "web", URL: "https://router/"}} {
		if err := ValidTarget(ok); err != nil {
			t.Errorf("%+v: %v", ok, err)
		}
	}
}
