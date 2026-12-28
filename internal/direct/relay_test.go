package direct

import (
	"bytes"
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/pion/logging"
	"github.com/pion/turn/v5"

	"helm/internal/proto"
	"helm/internal/ws"
)

func newRelay(t *testing.T) (*Relay, string) {
	t.Helper()
	c, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	r, err := NewRelay(c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r, c.LocalAddr().String()
}

// Two sides that cannot reach each other meet at the relay and exchange large messages over its one port.
func TestRelayCarriesASession(t *testing.T) {
	r, addr := newRelay(t)
	user, pass, leave := r.Admit()
	ice := []proto.ICE{{URLs: []string{"turn:" + addr + "?transport=udp"}, User: user, Password: pass}}
	v, p, _, viaServer := pair(t, Options{ICE: ice, onlyRelay: true}, Options{ICE: ice, onlyRelay: true})
	v.Try()
	waitDirect(t, v, p)
	if v.Route() != "relay" || p.Route() != "relay" {
		t.Fatalf("routes %q and %q", v.Route(), p.Route())
	}
	before := viaServer()
	msg := bytes.Repeat([]byte("helm"), 500_000)
	go func() {
		for range 5 {
			_ = p.WriteMessage(ws.OpBinary, msg)
		}
	}()
	start := time.Now()
	for i := range 5 {
		_, d, err := v.ReadMessage()
		if err != nil || !bytes.Equal(d, msg) {
			t.Fatalf("message %d: %v, %d bytes", i, err, len(d))
		}
	}
	t.Logf("10 MB in %s", time.Since(start))
	if viaServer() != before {
		t.Error("something went over the server route")
	}
	if r.Bytes() < int64(5*len(msg)) {
		t.Errorf("the relay counted %d bytes", r.Bytes())
	}
	leave() // the session is over: nothing passes any more
	for end := time.Now().Add(15 * time.Second); v.Direct() || p.Direct(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("still in use after leaving")
		}
	}
}

func client(t *testing.T, addr, user, pass string) (*turn.Client, net.PacketConn, error) {
	t.Helper()
	c, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	cl, err := turn.NewClient(&turn.ClientConfig{STUNServerAddr: addr, TURNServerAddr: addr, Username: user, Password: pass, Realm: relayRealm, Conn: c, LoggerFactory: logging.NewDefaultLoggerFactory()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	if err := cl.Listen(); err != nil {
		t.Fatal(err)
	}
	pc, err := cl.Allocate()
	return cl, pc, err
}

// The relay lets nobody in without the password of an open session, reaches nothing outside, and keeps sessions apart.
func TestRelayKeepsToItself(t *testing.T) {
	r, addr := newRelay(t)
	u1, p1, _ := r.Admit()
	u2, p2, leave2 := r.Admit()
	if _, _, err := client(t, addr, u1, "wrong"); err == nil {
		t.Fatal("a wrong password was accepted")
	}
	if _, _, err := client(t, addr, "nobody", p1); err == nil {
		t.Fatal("an unknown name was accepted")
	}
	_, a, err := client(t, addr, u1, p1)
	if err != nil {
		t.Fatal(err)
	}
	_, b, err := client(t, addr, u1, p1)
	if err != nil {
		t.Fatal(err)
	}
	_, other, err := client(t, addr, u2, p2)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(a.LocalAddr().String(), "192.0.2.1:") {
		t.Fatalf("address %s", a.LocalAddr())
	}

	// something on this machine that must not be reached
	target, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()
	if _, err := a.WriteTo([]byte("hello"), target.LocalAddr()); err == nil {
		t.Error("the relay accepted an outside address")
	}
	_ = target.SetReadDeadline(time.Now().Add(400 * time.Millisecond))
	if n, _, err := target.ReadFrom(make([]byte, 100)); err == nil {
		t.Fatalf("%d bytes reached an outside address", n)
	}

	got := func(c net.PacketConn) string {
		_ = c.SetReadDeadline(time.Now().Add(400 * time.Millisecond))
		buf := make([]byte, 100)
		n, _, _ := c.ReadFrom(buf)
		return string(buf[:n])
	}
	_, _ = b.WriteTo([]byte("x"), a.LocalAddr()) // each side has to allow the other first
	_, _ = other.WriteTo([]byte("x"), a.LocalAddr())
	_, _ = a.WriteTo([]byte("to b"), b.LocalAddr())
	_, _ = a.WriteTo([]byte("to other"), other.LocalAddr())
	if s := got(b); s != "to b" {
		t.Errorf("the same session got %q", s)
	}
	if s := got(other); s != "" {
		t.Errorf("another session got %q", s)
	}

	leave2()
	if _, _, err := client(t, addr, u2, p2); err == nil {
		t.Error("the password still works after the session")
	}
}

func TestProbe(t *testing.T) {
	_, addr := newRelay(t)
	d, seen, err := Probe(context.Background(), addr)
	if err != nil || d <= 0 || d > time.Second || !seen.IsLoopback() {
		t.Fatal(d, seen, err)
	}
	quiet, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer quiet.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	if _, _, err := Probe(ctx, quiet.LocalAddr().String()); err == nil || err.Error() != "no answer" {
		t.Fatal(err)
	}
}
