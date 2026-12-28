package direct

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/logging"
	"github.com/pion/stun/v4"
	"github.com/pion/turn/v5"
)

// Relay lets the viewer and the PC meet at the Helm server over one UDP port, when they cannot reach each other. It tells each
// side its outside address, with which they often find a direct way after all, and otherwise passes their packets on.
//
// It speaks STUN and TURN, which every browser knows. Unlike a common TURN server it opens no ports of its own and cannot reach
// anything: the addresses it hands out exist only inside it, and only the two sides of one session can write to each other there.
// What passes is encrypted between the viewer and the PC.
type Relay struct {
	srv *turn.Server

	mu    sync.Mutex
	users map[string]string // who may come in now, with their passwords
	rooms map[int]*relayEnd // by port of the inside address
	next  int
	bytes atomic.Int64
}

const (
	relayRealm   = "helm"
	maxRelayEnds = 40 // for one session: a browser asks once per network card and address of this server
)

var relayIP = net.IPv4(192, 0, 2, 1).To4() // an address reserved for documentation: no network uses it

// NewRelay serves on c until Close.
func NewRelay(c net.PacketConn) (*Relay, error) {
	r := &Relay{users: map[string]string{}, rooms: map[int]*relayEnd{}, next: 10000}
	quiet := logging.NewDefaultLoggerFactory()
	quiet.DefaultLogLevel = logging.LogLevelDisabled
	quiet.ScopeLevels = nil
	srv, err := turn.NewServer(turn.ServerConfig{
		Realm: relayRealm, LoggerFactory: quiet,
		AuthHandler: func(a *turn.RequestAttributes) (string, []byte, bool) {
			r.mu.Lock()
			pass, ok := r.users[a.Username]
			r.mu.Unlock()
			if !ok {
				return "", nil, false
			}
			return a.Username, turn.GenerateAuthKey(a.Username, relayRealm, pass), true
		},
		QuotaHandler: func(user, _ string, _ net.Addr) bool { return r.count(user) < maxRelayEnds },
		PacketConnConfigs: []turn.PacketConnConfig{{PacketConn: c, RelayAddressGenerator: r,
			PermissionHandler: func(_ net.Addr, peer net.IP) bool { return peer.Equal(relayIP) }}},
	})
	if err != nil {
		return nil, err
	}
	r.srv = srv
	return r, nil
}

// Close ends the service and the connection it was given.
func (r *Relay) Close() error { return r.srv.Close() }

// Bytes is how much it has passed on.
func (r *Relay) Bytes() int64 { return r.bytes.Load() }

// Admit lets the two sides of one session in, with a name and password of their own, until leave is called.
func (r *Relay) Admit() (user, password string, leave func()) {
	b := make([]byte, 40)
	_, _ = rand.Read(b)
	user, password = hex.EncodeToString(b[:12]), hex.EncodeToString(b[12:])
	r.mu.Lock()
	r.users[user] = password
	r.mu.Unlock()
	return user, password, func() {
		r.mu.Lock()
		delete(r.users, user)
		var ends []*relayEnd
		for _, e := range r.rooms {
			if e.user == user {
				ends = append(ends, e)
			}
		}
		r.mu.Unlock()
		for _, e := range ends {
			_ = e.Close()
		}
	}
}

func (r *Relay) count(user string) (n int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range r.rooms {
		if e.user == user {
			n++
		}
	}
	return
}

// Validate, AllocatePacketConn, AllocateListener and AllocateConn make the relay hand out its inside addresses.
func (r *Relay) Validate() error { return nil }

func (r *Relay) AllocatePacketConn(c turn.AllocateListenerConfig) (net.PacketConn, net.Addr, error) {
	if strings.HasSuffix(c.Network, "6") {
		return nil, nil, errors.New("not offered")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for range 50000 {
		if r.next++; r.next > 60000 {
			r.next = 10001
		}
		if r.rooms[r.next] == nil {
			e := &relayEnd{r: r, user: c.UserID, addr: &net.UDPAddr{IP: relayIP, Port: r.next}, in: make(chan relayPacket, 512), done: make(chan struct{}), wake: make(chan struct{})}
			r.rooms[r.next] = e
			return e, e.addr, nil
		}
	}
	return nil, nil, errors.New("full")
}

func (r *Relay) AllocateListener(turn.AllocateListenerConfig) (net.Listener, net.Addr, error) {
	return nil, nil, errors.New("not offered")
}

func (r *Relay) AllocateConn(turn.AllocateConnConfig) (net.Conn, error) {
	return nil, errors.New("not offered")
}

type relayPacket struct {
	from *net.UDPAddr
	b    []byte
}

// relayEnd is one inside address.
type relayEnd struct {
	r    *Relay
	user string
	addr *net.UDPAddr
	in   chan relayPacket
	done chan struct{}
	once sync.Once

	mu       sync.Mutex
	deadline time.Time
	wake     chan struct{} // closed and replaced when the deadline changes
}

func (e *relayEnd) WriteTo(b []byte, to net.Addr) (int, error) {
	u, ok := to.(*net.UDPAddr)
	if !ok || !u.IP.Equal(relayIP) {
		return len(b), nil // nowhere
	}
	e.r.mu.Lock()
	peer := e.r.rooms[u.Port]
	e.r.mu.Unlock()
	if peer == nil || peer.user != e.user {
		return len(b), nil
	}
	select {
	case peer.in <- relayPacket{e.addr, append([]byte(nil), b...)}:
		e.r.bytes.Add(int64(len(b)))
	default: // full: dropped, as a network does
	}
	return len(b), nil
}

func (e *relayEnd) ReadFrom(b []byte) (int, net.Addr, error) {
	for {
		e.mu.Lock()
		until, wake := e.deadline, e.wake
		e.mu.Unlock()
		var late <-chan time.Time
		if !until.IsZero() {
			t := time.NewTimer(time.Until(until))
			defer t.Stop()
			late = t.C
		}
		select {
		case p := <-e.in:
			return copy(b, p.b), p.from, nil
		case <-e.done:
			return 0, nil, net.ErrClosed
		case <-wake:
		case <-late:
			return 0, nil, &net.OpError{Op: "read", Net: "udp", Err: errLate{}}
		}
	}
}

type errLate struct{}

func (errLate) Error() string   { return "i/o timeout" }
func (errLate) Timeout() bool   { return true }
func (errLate) Temporary() bool { return true }

func (e *relayEnd) Close() error {
	e.once.Do(func() {
		close(e.done)
		e.r.mu.Lock()
		delete(e.r.rooms, e.addr.Port)
		e.r.mu.Unlock()
	})
	return nil
}

func (e *relayEnd) LocalAddr() net.Addr { return e.addr }

func (e *relayEnd) SetReadDeadline(t time.Time) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.deadline = t
	close(e.wake)
	e.wake = make(chan struct{})
	return nil
}

func (e *relayEnd) SetDeadline(t time.Time) error    { return e.SetReadDeadline(t) }
func (e *relayEnd) SetWriteDeadline(time.Time) error { return nil }

// Probe asks the relay at this address for an answer over UDP. It returns how long that takes and the address the relay
// sees us at.
func Probe(ctx context.Context, addr string) (delay time.Duration, seen net.IP, err error) {
	to, err := (&net.Resolver{}).LookupNetIP(ctx, "ip4", hostOf(addr))
	if err != nil {
		return 0, nil, err
	}
	_, p, err := net.SplitHostPort(addr)
	if err != nil {
		return 0, nil, err
	}
	port, err := strconv.ParseUint(p, 10, 16)
	if err != nil {
		return 0, nil, err
	}
	dst := net.UDPAddrFromAddrPort(netip.AddrPortFrom(to[0].Unmap(), uint16(port)))
	c, err := net.ListenPacket("udp4", ":0")
	if err != nil {
		return 0, nil, err
	}
	defer c.Close()
	buf := make([]byte, 1500)
	for try, good := 0, 0; try < 6 && good < 3 && ctx.Err() == nil; try++ {
		m := stun.MustBuild(stun.TransactionID, stun.BindingRequest)
		start := time.Now()
		if _, e := c.WriteTo(m.Raw, dst); e != nil {
			err = e
			break
		}
		_ = c.SetReadDeadline(start.Add(time.Second))
		for {
			n, _, e := c.ReadFrom(buf)
			if e != nil {
				err = e
				break
			}
			r := &stun.Message{Raw: append([]byte(nil), buf[:n]...)}
			var a stun.XORMappedAddress
			if r.Decode() != nil || r.TransactionID != m.TransactionID || a.GetFrom(r) != nil {
				continue
			}
			if d := time.Since(start); good == 0 || d < delay {
				delay = d
			}
			seen = a.IP
			good++
			break
		}
	}
	if seen != nil {
		return delay, seen, nil
	}
	if err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		err = errors.New("no answer")
	}
	return 0, nil, err
}

func hostOf(addr string) string {
	h, _, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	return h
}
