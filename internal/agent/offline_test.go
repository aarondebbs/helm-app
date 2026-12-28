package agent

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"helm/internal/proto"
)

func offlineAgent(t *testing.T, server, dir string) *Agent {
	t.Helper()
	a, err := New(Config{Server: server, DataDir: dir, Version: "1.0.0", AllowInsecure: true}, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// statusOf runs the agent until it says in what state it is, and returns what the tray icon reads.
func statusOf(t *testing.T, a *Agent, state string) TrayStatus {
	t.Helper()
	_ = os.Remove(statusPath()) // of the run before
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { a.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	var s TrayStatus
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		s = TrayStatus{}
		b, err := os.ReadFile(statusPath())
		if err == nil && json.Unmarshal(b, &s) == nil && s.State == state && s.Control != "" {
			return s
		}
	}
	t.Fatalf("never %s: %+v", state, s)
	return s
}

// deadServer is an address where nothing listens.
func deadServer(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return "http://" + l.Addr().String()
}

func TestStartWhileTheServerIsAway(t *testing.T) {
	t.Setenv("HELM_PUBLIC_DIR", t.TempDir())
	dir, server := t.TempDir(), deadServer(t)

	// a PC that never reached the server still shows its icon
	if s := statusOf(t, offlineAgent(t, server, dir), "offline"); !s.ShowTray {
		t.Errorf("no icon on a PC that never reached the server: %+v", s)
	}

	want := proto.Config{Org: "Harbour IT", SupportText: "Call 21", ShowTray: true, AllowSupport: true, Accent: "#112233"}
	logo := "iVBORw0KGgo="
	sent := want
	sent.Logo = logo
	offlineAgent(t, server, dir).setConfig(sent)
	a := offlineAgent(t, server, dir)
	s := statusOf(t, a, "offline")
	if s.Org != want.Org || s.SupportText != want.SupportText || !s.ShowTray || !s.AllowSupport || s.Accent != want.Accent || !s.HasLogo || len(a.logoPNG) == 0 {
		t.Errorf("after a restart without the server: %+v", s)
	}

	// an icon that the administrator hid stays hidden
	offlineAgent(t, server, dir).setConfig(proto.Config{Org: "Harbour IT"})
	if s := statusOf(t, offlineAgent(t, server, dir), "offline"); s.ShowTray {
		t.Error("the hidden icon came back")
	}
	// the profile of another server does not count, and neither does a damaged file
	if s := statusOf(t, offlineAgent(t, deadServer(t), dir), "offline"); s.Org != "" || !s.ShowTray {
		t.Errorf("kept the profile of another server: %+v", s)
	}
	_ = os.WriteFile(filepath.Join(dir, "profile.json"), []byte("{"), 0o600)
	if s := statusOf(t, offlineAgent(t, server, dir), "offline"); !s.ShowTray {
		t.Error("no icon after a damaged profile")
	}
}

// The server is off when the PC starts and comes back later: the agent connects without help.
func TestConnectsOnceTheServerIsBack(t *testing.T) {
	t.Setenv("HELM_PUBLIC_DIR", t.TempDir())
	server := deadServer(t)
	a := offlineAgent(t, server, t.TempDir())
	if err := a.saveCreds(&creds{Server: server, DeviceID: "d", Secret: "s"}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { a.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	time.Sleep(time.Second)
	came := make(chan struct{}, 9)
	l, err := net.Listen("tcp", server[len("http://"):])
	if err != nil {
		t.Skip("the port was taken meanwhile")
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ws/agent" && r.Header.Get("X-Helm-Device") == "d" {
			came <- struct{}{}
		}
		http.Error(w, "enough", http.StatusServiceUnavailable)
	}))
	srv.Listener.Close()
	srv.Listener = l
	srv.Start()
	defer srv.Close()
	select {
	case <-came:
	case <-time.After(30 * time.Second):
		t.Fatal("the agent did not try again")
	}
}
