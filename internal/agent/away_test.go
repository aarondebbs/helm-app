package agent

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"helm/internal/proto"
	"helm/internal/ws"
)

func TestOutageReport(t *testing.T) {
	t0 := time.Now()
	var o outageLog
	o.begin(t0, false)
	o.fail(proto.AwayNoNet, "x")
	o.fail(proto.AwayDNS, "no such host")
	o.fail(proto.AwayDNS, "no such host")
	if r := o.end(t0.Add(10 * time.Minute)); r == nil || r.Reason != proto.AwayDNS || r.Detail != "no such host" || r.To-r.From != 600 {
		t.Errorf("got %+v", r)
	}
	if r := o.end(t0.Add(20 * time.Minute)); r != nil {
		t.Errorf("reported twice: %+v", r)
	}
	o.begin(t0, false)
	o.fail(proto.AwayDNS, "x")
	if r := o.end(t0.Add(5 * time.Second)); r != nil {
		t.Errorf("a blip was reported: %+v", r)
	}
	o.begin(t0, false)
	o.fail(proto.AwayNoLink, "x") // the network is not up at once after waking
	o.sleptFor(8 * time.Hour)
	if r := o.end(t0.Add(8*time.Hour + time.Minute)); r == nil || r.Reason != proto.AwayAsleep {
		t.Errorf("got %+v", r)
	}
	o.begin(t0, true)
	o.fail(proto.AwayNoLink, "x")
	if r := o.end(t0.Add(20 * time.Second)); r == nil || r.Reason != proto.AwayRestart {
		t.Errorf("got %+v", r)
	}
	o.begin(t0, true)
	o.fail(proto.AwayDNS, "x")
	if r := o.end(t0.Add(3 * time.Hour)); r == nil || r.Reason != proto.AwayDNS {
		t.Errorf("a name lookup that failed for hours after the start: got %+v", r)
	}
}

func TestDiagnose(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	old := internetProbes
	defer func() { internetProbes = old }()
	online, none := []string{ln.Addr().String()}, []string{"127.0.0.1:1"}
	ctx := context.Background()

	srv := httptest.NewTLSServer(http.NotFoundHandler())
	defer srv.Close()
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	_, certErr := ws.Dial(ctx, "wss://"+srv.Listener.Addr().String()+"/", ws.DialOptions{})
	_, notTLS := tls.Dial("tcp", httptest.NewServer(http.NotFoundHandler()).Listener.Addr().String(), &tls.Config{ServerName: "x"})
	dns := &net.OpError{Op: "dial", Err: &net.DNSError{Err: "no such host", Name: "x"}}
	cases := []struct {
		name   string
		err    error
		probes []string
		want   string
	}{
		{"wrong identity", &ws.HandshakeError{Status: 401}, online, proto.AwayIdentity},
		{"funnel without server", &ws.HandshakeError{Status: 502}, online, proto.AwayServerErr},
		{"unknown certificate", certErr, online, proto.AwayTLS},
		{"not a secure server", notTLS, online, proto.AwayTLS},
		{"name lookup", dns, online, proto.AwayDNS},
		{"name lookup without internet", dns, none, proto.AwayNoNet},
		{"no answer", errors.New("i/o timeout"), online, proto.AwayServer},
	}
	linked := hasNetwork()
	for _, c := range cases {
		internetProbes = c.probes
		got, _ := diagnose(ctx, c.err)
		if !linked && (c.want == proto.AwayDNS || c.want == proto.AwayNoNet || c.want == proto.AwayServer) {
			c.want = proto.AwayNoLink
		}
		if got != c.want {
			t.Errorf("%s: got %s, want %s (%v)", c.name, got, c.want, c.err)
		}
	}
}

func TestCheckNamesTheProblem(t *testing.T) {
	known := "good"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/healthz":
			w.Write([]byte(`{"status":"ok","version":"9.9.9"}`))
		case r.Header.Get("Authorization") != "Bearer "+known:
			w.WriteHeader(401)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	old := internetProbes
	internetProbes = []string{srv.Listener.Addr().String()}
	defer func() { internetProbes = old }()
	if !hasNetwork() {
		t.Skip("needs a network interface")
	}
	run := func(server, secret string) string {
		dir := t.TempDir()
		if secret != "" {
			os.WriteFile(filepath.Join(dir, "device.json"), []byte(`{"server":"x","deviceId":"d1","secret":"`+secret+`"}`), 0o600)
		}
		var sb strings.Builder
		Check(context.Background(), &sb, Config{Server: server, DataDir: dir, Version: "test", AllowInsecure: true})
		return sb.String()
	}
	if out := run(srv.URL, "good"); !strings.Contains(out, "version 9.9.9") || !strings.Contains(out, "accepts this computer's identity") {
		t.Errorf("healthy: %s", out)
	}
	if out := run(srv.URL, "old"); !strings.Contains(out, "does not know this computer") {
		t.Errorf("removed: %s", out)
	}
	if out := run(srv.URL, ""); !strings.Contains(out, "no Helm identity") {
		t.Errorf("new: %s", out)
	}
	portal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("<html>sign in</html>")) }))
	defer portal.Close()
	if out := run(portal.URL, "good"); !strings.Contains(out, "not a Helm server") {
		t.Errorf("sign-in page: %s", out)
	}
	if out := run("http://helm.invalid", "good"); !strings.Contains(out, "DNS") {
		t.Errorf("name lookup: %s", out)
	}
}
