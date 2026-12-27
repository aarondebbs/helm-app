package direct

import (
	"bytes"
	"encoding/binary"
	"io"
	"math/rand"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/transport/v5"
	"github.com/pion/transport/v5/stdnet"

	"helm/internal/ws"
)

// pipe is a slow server route between two ends.
type pipe struct {
	in, out chan message
	end     chan struct{}
	mu      *sync.Mutex
	bytes   *int
}

func (p *pipe) ReadMessage() (int, []byte, error) {
	select {
	case m := <-p.in:
		time.Sleep(2 * time.Millisecond)
		return m.op, m.data, nil
	case <-p.end:
		return 0, nil, io.EOF
	}
}

func (p *pipe) WriteMessage(op int, d []byte) error {
	p.mu.Lock()
	*p.bytes += len(d)
	p.mu.Unlock()
	select {
	case p.out <- message{op, append([]byte{}, d...)}:
		return nil
	case <-p.end:
		return io.EOF
	}
}

func pair(t *testing.T, vo, po Options) (viewer, pc *Mux, end chan struct{}, viaServer func() int) {
	a, b, end := make(chan message, 64), make(chan message, 64), make(chan struct{})
	var mu sync.Mutex
	n := 0
	vo.Offer, vo.loopback, po.loopback = true, true, true
	var over atomic.Bool // a connection may still be ending when the test is done, and must not log to it then
	logf := func(f string, a ...any) {
		if !over.Load() {
			t.Logf(f, a...)
		}
	}
	vo.Log, po.Log = logf, logf
	viewer, pc = New(&pipe{a, b, end, &mu, &n}, vo), New(&pipe{b, a, end, &mu, &n}, po)
	t.Cleanup(func() { over.Store(true); viewer.Close(); pc.Close() })
	return viewer, pc, end, func() int { mu.Lock(); defer mu.Unlock(); return n }
}

func waitDirect(t *testing.T, ms ...*Mux) {
	t.Helper()
	for i := 0; i < 1000; i++ {
		ok := true
		for _, m := range ms {
			ok = ok && m.Direct()
		}
		if ok {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("no direct route")
}

// Messages sent before, during and after the change arrive once each, whole and in order.
func TestChangeOfRouteKeepsTheOrder(t *testing.T) {
	v, p, _, server := pair(t, Options{}, Options{})
	send := func(m *Mux, seed int64, n int) {
		r := rand.New(rand.NewSource(seed))
		for i := range n {
			size := 4 + r.Intn(100)
			if i%25 == 0 {
				size = 700 << 10 // many pieces
			}
			b := make([]byte, size)
			r.Read(b)
			binary.BigEndian.PutUint32(b, uint32(i))
			if err := m.WriteMessage(1+i%2, b); err != nil {
				t.Error(err)
				return
			}
			time.Sleep(time.Millisecond)
		}
	}
	check := func(m *Mux, seed int64, n int, done chan bool) {
		defer close(done)
		r := rand.New(rand.NewSource(seed))
		for i := range n {
			size := 4 + r.Intn(100)
			if i%25 == 0 {
				size = 700 << 10
			}
			want := make([]byte, size)
			r.Read(want)
			binary.BigEndian.PutUint32(want, uint32(i))
			op, d, err := m.ReadMessage()
			if err != nil || op != 1+i%2 || !bytes.Equal(d, want) {
				t.Errorf("message %d: kind %d, %d bytes instead of %d, %v", i, op, len(d), size, err)
				return
			}
		}
	}
	const n = 1500
	d1, d2 := make(chan bool), make(chan bool)
	go check(v, 1, n, d1)
	go check(p, 2, n, d2)
	go send(p, 1, n)
	go send(v, 2, n)
	time.Sleep(50 * time.Millisecond)
	v.Try()
	for _, d := range []chan bool{d1, d2} {
		select {
		case <-d:
		case <-time.After(60 * time.Second):
			t.Fatal("stuck")
		}
	}
	waitDirect(t, v, p)
	before := server()
	_ = p.WriteMessage(ws.OpBinary, make([]byte, 1<<20))
	if _, d, err := v.ReadMessage(); err != nil || len(d) != 1<<20 || server() != before {
		t.Fatalf("%d bytes, %v; %d bytes went over the server", len(d), err, server()-before)
	}
}

func TestBrokenDirectRouteFallsBackAndTriesAgain(t *testing.T) {
	lost, undone := make(chan bool, 4), make(chan bool, 4)
	v, p, end, _ := pair(t, Options{retry: 300 * time.Millisecond}, Options{Lost: func() { lost <- true },
		Prepare: func(lo, hi uint16) func() { return func() { undone <- true } }})
	v.Try()
	waitDirect(t, v, p)
	v.mu.Lock()
	w := v.cur
	v.mu.Unlock()
	_ = w.pc.Close() // as when the network between them is gone
	for name, c := range map[string]chan bool{"lost": lost, "undone": undone} {
		select {
		case <-c:
		case <-time.After(20 * time.Second):
			t.Fatal(name)
		}
	}
	go func() { _ = p.WriteMessage(ws.OpText, []byte("still here")) }()
	if _, d, err := v.ReadMessage(); err != nil || string(d) != "still here" {
		t.Fatalf("%q %v", d, err)
	}
	waitDirect(t, v, p) // second attempt
	close(end)          // signed out: everything ends
	if _, _, err := p.ReadMessage(); err == nil {
		t.Fatal("the session went on without the server")
	}
	if err := p.WriteMessage(ws.OpText, []byte("x")); err == nil {
		t.Fatal("wrote after the end")
	}
	select {
	case <-undone:
	case <-time.After(5 * time.Second):
		t.Fatal("the firewall stayed open")
	}
}

func TestNoDirectRouteChangesNothing(t *testing.T) {
	v, p, _, _ := pair(t, Options{}, Options{})
	go v.handle(signal{T: "rtc", ID: 9, Off: true}) // nonsense is ignored
	go p.handle(signal{T: "rtc", ID: 1, Offer: "rubbish"})
	go func() { _ = v.WriteMessage(ws.OpText, []byte(`{"t":"kd"}`)) }()
	if _, d, err := p.ReadMessage(); err != nil || string(d) != `{"t":"kd"}` {
		t.Fatalf("%q %v", d, err)
	}
}

// narrow is a network that carries small packets only, like a VPN with a small packet size.
type narrow struct {
	*stdnet.Net
	limit *atomic.Int32
}

type narrowConn struct {
	transport.UDPConn
	limit *atomic.Int32
}

func (n narrow) ListenUDP(network string, a *net.UDPAddr) (transport.UDPConn, error) {
	c, err := n.Net.ListenUDP(network, a)
	return narrowConn{c, n.limit}, err
}

func (c narrowConn) WriteTo(b []byte, a net.Addr) (int, error) {
	if len(b) > int(c.limit.Load()) {
		return len(b), nil // lost without a word
	}
	return c.UDPConn.WriteTo(b, a)
}

func TestStuckDirectRouteIsLeftWithinSeconds(t *testing.T) {
	std, err := stdnet.NewNet()
	if err != nil {
		t.Fatal(err)
	}
	limit := &atomic.Int32{}
	limit.Store(9000)
	lost := make(chan bool, 1)
	v, p, _, server := pair(t, Options{retry: 200 * time.Millisecond}, Options{net: narrow{std, limit}, Lost: func() { lost <- true }})
	v.Try()
	waitDirect(t, v, p)
	got := make(chan int, 64)
	go func() {
		for {
			_, d, err := v.ReadMessage()
			if err != nil {
				return
			}
			got <- len(d)
		}
	}()
	_ = p.WriteMessage(ws.OpBinary, make([]byte, 50000))
	if n := <-got; n != 50000 {
		t.Fatal(n)
	}
	limit.Store(600) // from now on only small packets pass
	before, start := server(), time.Now()
	for range 20 { // more than the send queue holds: the writer waits
		if err := p.WriteMessage(ws.OpBinary, make([]byte, 100000)); err != nil {
			t.Fatal(err)
		}
	}
	if d := time.Since(start); d > 6*time.Second {
		t.Fatalf("left after %s", d)
	}
	<-lost
	if server() == before {
		t.Fatal("nothing went over the server")
	}
	for i := 0; v.Direct(); i++ { // until the news has reached the viewer; what it sends before that is lost, see Options.Lost
		if i > 1000 {
			t.Fatal("the viewer stayed on the stuck route")
		}
		time.Sleep(10 * time.Millisecond)
	}
	_ = v.WriteMessage(ws.OpText, []byte("key"))
	if _, d, err := p.ReadMessage(); err != nil || string(d) != "key" {
		t.Fatalf("%q %v", d, err)
	}
	time.Sleep(time.Second)
	if p.Direct() || v.Direct() {
		t.Fatal("it went back to the stuck route")
	}
}

// A quiet screen is not a stuck route.
func TestQuietDirectRouteStays(t *testing.T) {
	v, p, _, _ := pair(t, Options{}, Options{})
	v.Try()
	waitDirect(t, v, p)
	go func() {
		for {
			if _, _, err := v.ReadMessage(); err != nil {
				return
			}
		}
	}()
	for range 3 {
		_ = p.WriteMessage(ws.OpBinary, make([]byte, 300000))
		time.Sleep(1500 * time.Millisecond)
	}
	if !p.Direct() || !v.Direct() {
		t.Fatal("a working route was left")
	}
}
