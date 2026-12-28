package ws

import (
	"bufio"
	"bytes"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func echoServer(t *testing.T) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := Upgrade(w, r, nil)
		if err != nil {
			return
		}
		c.SetReadLimit(1 << 20)
		for {
			op, d, err := c.ReadMessage()
			if err != nil {
				return
			}
			if string(d) == "bye" {
				c.Close(CloseNormal, "bye")
				return
			}
			if err := c.WriteMessage(op, d); err != nil {
				return
			}
		}
	}))
}

func TestEcho(t *testing.T) {
	s := echoServer(t)
	defer s.Close()
	c, err := Dial(context.Background(), "ws"+strings.TrimPrefix(s.URL, "http")+"/x?a=b", DialOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(CloseNormal, "")
	for _, size := range []int{0, 1, 125, 126, 65535, 65536, 500000} {
		msg := bytes.Repeat([]byte{'a'}, size)
		if err := c.WriteMessage(OpBinary, msg); err != nil {
			t.Fatal(err)
		}
		op, got, err := c.ReadMessage()
		if err != nil || op != OpBinary || !bytes.Equal(got, msg) {
			t.Fatalf("size %d: op=%d err=%v len=%d", size, op, err, len(got))
		}
	}
	_ = c.WriteText("héllo")
	op, got, _ := c.ReadMessage()
	if op != OpText || string(got) != "héllo" {
		t.Fatal("text mismatch")
	}
	_ = c.WriteText("bye")
	_, _, err = c.ReadMessage()
	if ce, ok := err.(*CloseError); !ok || ce.Code != CloseNormal {
		t.Fatalf("want close error, got %v", err)
	}
}

func TestReadLimit(t *testing.T) {
	s := echoServer(t)
	defer s.Close()
	c, err := Dial(context.Background(), "ws"+strings.TrimPrefix(s.URL, "http"), DialOptions{})
	if err != nil {
		t.Fatal(err)
	}
	_ = c.WriteMessage(OpBinary, make([]byte, 2<<20))
	if _, _, err := c.ReadMessage(); err == nil {
		t.Fatal("expected error for oversize message")
	}
}

func TestIdleTimeoutAndKeepAlive(t *testing.T) {
	s := echoServer(t)
	defer s.Close()
	c, err := Dial(context.Background(), "ws"+strings.TrimPrefix(s.URL, "http"), DialOptions{})
	if err != nil {
		t.Fatal(err)
	}
	c.SetIdleTimeout(300 * time.Millisecond)
	start := time.Now()
	if _, _, err := c.ReadMessage(); err == nil {
		t.Fatal("expected timeout")
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("timeout too slow")
	}
}

func TestBadHandshake(t *testing.T) {
	s := httptest.NewServer(http.NotFoundHandler())
	defer s.Close()
	_, err := Dial(context.Background(), "ws"+strings.TrimPrefix(s.URL, "http"), DialOptions{})
	if he, ok := err.(*HandshakeError); !ok || he.Status != 404 {
		t.Fatalf("got %v", err)
	}
}

// slowLink passes bytes on in small pieces with pauses, as a congested connection does.
type slowLink struct {
	net.Conn
	piece int
	pause time.Duration
}

func (l slowLink) Read(p []byte) (int, error) {
	time.Sleep(l.pause)
	return l.Conn.Read(p[:min(len(p), l.piece)])
}

// A large frame that takes longer than the idle time is fine as long as some of it keeps coming; silence is not.
func TestIdleTimeCountsBytes(t *testing.T) {
	a, b := net.Pipe()
	from := newConn(a, bufio.NewReader(a), false)
	to := newConn(b, bufio.NewReaderSize(slowLink{b, 1000, 20 * time.Millisecond}, 16), true)
	to.SetIdleTimeout(150 * time.Millisecond)
	msg := bytes.Repeat([]byte{'x'}, 30000) // 30 pieces, 600 ms
	go func() { _ = from.WriteMessage(OpBinary, msg) }()
	if _, got, err := to.ReadMessage(); err != nil || !bytes.Equal(got, msg) {
		t.Fatalf("large frame: %v, %d bytes", err, len(got))
	}
	start := time.Now()
	if _, _, err := to.ReadMessage(); err == nil || time.Since(start) > time.Second {
		t.Fatalf("silence was not noticed: %v after %s", err, time.Since(start))
	}
}

// A shorter idle time applies to a read that is already waiting.
func TestIdleTimeWhileReading(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	c := newConn(b, bufio.NewReader(b), true)
	c.SetIdleTimeout(time.Minute)
	done := make(chan struct{})
	go func() { _, _, _ = c.ReadMessage(); close(done) }()
	time.Sleep(50 * time.Millisecond)
	c.SetIdleTimeout(50 * time.Millisecond)
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("the read kept its old deadline")
	}
}
