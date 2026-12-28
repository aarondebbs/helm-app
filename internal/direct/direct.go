// Package direct gives a remote screen a second, shorter way between the viewer and the PC. A session always starts, and
// stays, on the route over the Helm server. Over that route both sides agree on a WebRTC data channel; when they reach
// each other directly (same network, Tailscale or another VPN) the traffic moves there, and moves back when it breaks.
//
// The server route remains the lifeline: when it closes, for example because the person signed out, the session ends.
// The browser speaks the same protocol, see web/direct.js.
package direct

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/logging"
	"github.com/pion/transport/v5"
	"github.com/pion/webrtc/v4"

	"helm/internal/proto"
	"helm/internal/ws"
)

// Conn is the route over the server.
type Conn interface {
	ReadMessage() (int, []byte, error)
	WriteMessage(op int, data []byte) error
}

// Options says how this side takes part.
type Options struct {
	Offer   bool                       // the viewer proposes, the PC answers
	Prepare func(lo, hi uint16) func() // called before listening, e.g. to open the firewall; the result undoes it
	Changed func(direct bool)          // the traffic moved; must not block
	Lost    func()                     // the direct way broke, and what was travelling on it is lost
	Log     func(format string, args ...any)
	ICE     []proto.ICE // where both sides can meet when they do not reach each other, see Relay

	onlyRelay bool          // for tests
	retry     time.Duration // for tests
	loopback  bool
	net       transport.Net
}

// signal is a text message about the direct way on the server route.
type signal struct {
	T      string `json:"t"` // always "rtc"
	ID     int    `json:"id"`
	Offer  string `json:"offer,omitempty"`
	Answer string `json:"answer,omitempty"`
	Go     bool   `json:"go,omitempty"`  // the last message on this route: what follows comes directly
	Off    bool   `json:"off,omitempty"` // back to this route
}

const (
	chunkSize  = 32 << 10 // every browser accepts this much in one piece
	maxMessage = 32 << 20
	maxQueued  = 512 << 10 // more than this waiting to be sent: hold the writer back
	giveUp     = 15 * time.Second
	retryAfter = 30 * time.Second
	maxTries   = 6
	stalled    = 3 * time.Second // nothing of what was sent arrived for this long

	// the ports the PC listens on while a session looks for a direct way
	portLo, portHi = 47810, 47829

	flagLast = 1
	flagText = 2
)

type message struct {
	op   int
	data []byte
}

// Mux carries the messages of one session over whichever route is in use, in order.
type Mux struct {
	c  Conn
	o  Options
	in chan message

	done    chan struct{} // the server route has ended
	endOnce sync.Once
	err     error

	wmu sync.Mutex // one message at a time, and the change of route between two of them
	out *way       // the direct way that is used for sending, or nil

	mu    sync.Mutex
	ice   []proto.ICE
	stuck bool // a direct way was open and carried nothing: not again in this session
	cur   *way // the newest attempt
	tries int
}

// way is one attempt at a direct connection.
type way struct {
	id   int
	pc   *webrtc.PeerConnection
	dc   *webrtc.DataChannel
	open chan struct{} // the other side has moved: its messages may be passed on
	dead chan struct{}
	room chan struct{} // the send queue has space again
	undo func()

	openOnce, deadOnce sync.Once
	sent               atomic.Uint64
	relayed            atomic.Bool
	part               []byte
}

// New starts to carry a session. Close must be called to end it.
func New(c Conn, o Options) *Mux {
	if o.Log == nil {
		o.Log = func(string, ...any) {}
	}
	if o.retry == 0 {
		o.retry = retryAfter
	}
	m := &Mux{c: c, o: o, ice: o.ICE, in: make(chan message, 16), done: make(chan struct{})}
	go m.readServer()
	return m
}

// Close ends the direct way. The server route belongs to the caller.
func (m *Mux) Close() {
	m.end(errors.New("closed"))
	m.mu.Lock()
	w := m.cur
	m.mu.Unlock()
	if w != nil {
		w.close()
	}
}

// Reset forgets the direct way, because the PC's side has started again. The caller then looks for a new one with Try.
func (m *Mux) Reset() {
	m.wmu.Lock()
	m.mu.Lock()
	w := m.cur
	m.cur, m.stuck, m.tries = nil, false, 0
	m.mu.Unlock()
	used := m.out != nil
	m.out = nil
	m.wmu.Unlock()
	if w != nil {
		w.close() // before its failure could be reported: the new side knows nothing of it
	}
	if used && m.o.Changed != nil {
		m.o.Changed(false)
	}
}

func (m *Mux) end(err error) {
	m.endOnce.Do(func() { m.err = err; close(m.done) })
}

// Direct reports whether messages leave over the direct way.
func (m *Mux) Direct() bool {
	m.wmu.Lock()
	defer m.wmu.Unlock()
	return m.out != nil
}

// SetICE names the places to meet for the next attempt.
func (m *Mux) SetICE(l []proto.ICE) {
	m.mu.Lock()
	m.ice = l
	m.mu.Unlock()
}

// Route is "direct" or "relay" (through the Relay) while messages leave that way, and empty for the route over the server.
func (m *Mux) Route() string {
	m.wmu.Lock()
	defer m.wmu.Unlock()
	switch {
	case m.out == nil:
		return ""
	case m.out.relayed.Load():
		return "relay"
	}
	return "direct"
}

// ReadMessage returns the next message, whichever way it came.
func (m *Mux) ReadMessage() (int, []byte, error) {
	select {
	case x := <-m.in:
		return x.op, x.data, nil
	case <-m.done:
	}
	select { // what arrived before the end
	case x := <-m.in:
		return x.op, x.data, nil
	default:
		return 0, nil, m.err
	}
}

// WriteMessage sends a message over the route in use.
func (m *Mux) WriteMessage(op int, data []byte) error {
	m.wmu.Lock()
	defer m.wmu.Unlock()
	select {
	case <-m.done:
		return m.err
	default:
	}
	if m.out != nil {
		if m.out.write(op, data) == nil {
			return nil
		}
		m.backLocked()
	}
	return m.c.WriteMessage(op, data)
}

func (m *Mux) signal(s signal) {
	s.T = "rtc"
	b, _ := json.Marshal(s)
	_ = m.c.WriteMessage(ws.OpText, b)
}

// backLocked returns to the server route.
func (m *Mux) backLocked() {
	w := m.out
	m.out = nil
	go w.close()
	m.signal(signal{ID: w.id, Off: true})
	m.o.Log("direct route ended, back to the route over the server")
	if m.o.Changed != nil {
		m.o.Changed(false)
	}
	if m.o.Lost != nil {
		go m.o.Lost() // it may want to write
	}
	m.later()
}

func (m *Mux) readServer() {
	for {
		op, d, err := m.c.ReadMessage()
		if err != nil {
			m.end(err)
			return
		}
		if op == ws.OpText && len(d) < 64<<10 {
			var s signal
			if json.Unmarshal(d, &s) == nil && s.T == "rtc" {
				m.handle(s)
				continue
			}
		}
		select {
		case m.in <- message{op, d}:
		case <-m.done:
			return
		}
	}
}

func (m *Mux) handle(s signal) {
	m.mu.Lock()
	w := m.cur
	m.mu.Unlock()
	switch {
	case s.Offer != "" && !m.o.Offer:
		go m.answer(s)
	case w == nil || w.id != s.ID:
	case s.Answer != "" && m.o.Offer:
		if err := w.pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: s.Answer}); err != nil {
			m.fail(w)
		}
	case s.Go:
		w.openOnce.Do(func() { close(w.open) })
	case s.Off:
		m.fail(w)
	}
}

// fail gives an attempt up, whether it was in use or not.
func (m *Mux) fail(w *way) {
	first := false
	w.deadOnce.Do(func() { first = true; close(w.dead) }) // frees a writer that waits for it
	if !first {
		return
	}
	go func() {
		m.wmu.Lock()
		used := m.out == w
		if used {
			m.backLocked()
		}
		m.wmu.Unlock()
		w.close()
		if !used {
			m.later()
		}
	}()
}

// later tries again after a while: the viewer may have moved to another network.
func (m *Mux) later() {
	if !m.o.Offer {
		return
	}
	time.AfterFunc(m.o.retry, m.Try)
}

// Try looks for a direct way. Only the viewer calls it, once the picture is there.
func (m *Mux) Try() {
	select {
	case <-m.done:
		return
	default:
	}
	m.mu.Lock()
	if m.stuck || m.tries >= maxTries || m.cur != nil && !m.cur.isDead() {
		m.mu.Unlock()
		return
	}
	m.tries++
	id := m.tries
	m.mu.Unlock()
	w, err := m.newWay(id)
	if err != nil {
		m.o.Log("direct route: %v", err)
		return
	}
	ordered := true
	dc, err := w.pc.CreateDataChannel("helm", &webrtc.DataChannelInit{Ordered: &ordered})
	if err != nil {
		w.close()
		return
	}
	m.use(w, dc)
	offer, err := w.pc.CreateOffer(nil)
	if err == nil {
		err = w.describe(offer)
	}
	if err != nil {
		w.close()
		return
	}
	m.signal(signal{ID: id, Offer: w.pc.LocalDescription().SDP})
}

func (m *Mux) answer(s signal) {
	m.mu.Lock()
	busy := m.stuck || m.cur != nil && !m.cur.isDead() || m.tries >= maxTries
	if !busy {
		m.tries++
	}
	m.mu.Unlock()
	if busy {
		return
	}
	w, err := m.newWay(s.ID)
	if err != nil {
		m.o.Log("direct route: %v", err)
		return
	}
	w.pc.OnDataChannel(func(dc *webrtc.DataChannel) { m.use(w, dc) })
	err = w.pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: s.Offer})
	var ans webrtc.SessionDescription
	if err == nil {
		ans, err = w.pc.CreateAnswer(nil)
	}
	if err == nil {
		err = w.describe(ans)
	}
	if err != nil {
		m.o.Log("direct route: %v", err)
		w.close()
		return
	}
	m.signal(signal{ID: s.ID, Answer: w.pc.LocalDescription().SDP})
}

// describe sets this side's description and waits until its addresses are known.
func (w *way) describe(d webrtc.SessionDescription) error {
	ready := webrtc.GatheringCompletePromise(w.pc)
	met := make(chan struct{}) // the relay has answered: another of its addresses may be out of reach and is not waited for
	var once sync.Once
	w.pc.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c != nil && c.Typ == webrtc.ICECandidateTypeRelay {
			once.Do(func() { time.AfterFunc(400*time.Millisecond, func() { close(met) }) })
		}
	})
	if err := w.pc.SetLocalDescription(d); err != nil {
		return err
	}
	select {
	case <-ready:
	case <-met:
	case <-time.After(3 * time.Second):
	}
	return nil
}

func (m *Mux) newWay(id int) (*way, error) {
	w := &way{id: id, open: make(chan struct{}), dead: make(chan struct{}), room: make(chan struct{}, 1), undo: func() {}}
	quiet := logging.NewDefaultLoggerFactory()
	quiet.DefaultLogLevel = logging.LogLevelDisabled
	quiet.ScopeLevels = nil
	se := webrtc.SettingEngine{LoggerFactory: quiet}
	se.SetICEMulticastDNSMode(ice.MulticastDNSModeDisabled) // a browser hides its address behind such a name; the PC learns it from the first packet
	se.SetICETimeouts(4*time.Second, 4*time.Second, time.Second)
	se.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4, webrtc.NetworkTypeUDP6})
	se.SetIncludeLoopbackCandidate(m.o.loopback)
	if m.o.net != nil {
		se.SetNet(m.o.net)
	}
	if !m.o.Offer {
		if err := se.SetEphemeralUDPPortRange(portLo, portHi); err != nil {
			return nil, err
		}
		if m.o.Prepare != nil {
			w.undo = m.o.Prepare(portLo, portHi)
		}
	}
	conf := webrtc.Configuration{}
	m.mu.Lock()
	for _, x := range m.ice {
		urls := x.URLs // a browser learns its outside address from the relay as well, here it has to be asked for by name
		for _, u := range x.URLs {
			if at, ok := strings.CutPrefix(u, "turn:"); ok {
				at, _, _ = strings.Cut(at, "?")
				urls = append(urls[:len(urls):len(urls)], "stun:"+at)
			}
		}
		conf.ICEServers = append(conf.ICEServers, webrtc.ICEServer{URLs: urls, Username: x.User, Credential: x.Password})
	}
	m.mu.Unlock()
	if m.o.onlyRelay || os.Getenv("HELM_ROUTE") == "short" { // to try that way where a direct one would win
		conf.ICETransportPolicy = webrtc.ICETransportPolicyRelay
	}
	pc, err := webrtc.NewAPI(webrtc.WithSettingEngine(se)).NewPeerConnection(conf)
	if err != nil {
		w.undo()
		return nil, err
	}
	w.pc = pc
	pc.OnConnectionStateChange(func(s webrtc.PeerConnectionState) {
		if s == webrtc.PeerConnectionStateFailed || s == webrtc.PeerConnectionStateClosed {
			m.fail(w)
		}
	})
	m.mu.Lock()
	m.cur = w
	m.mu.Unlock()
	time.AfterFunc(giveUp, func() {
		if dc := w.channel(); dc == nil || dc.ReadyState() != webrtc.DataChannelStateOpen {
			m.fail(w)
		}
	})
	go func() { // the end of the session is the end of this
		select {
		case <-m.done:
			w.close()
		case <-w.dead:
		}
	}()
	return w, nil
}

var chanMu sync.Mutex

func (w *way) channel() *webrtc.DataChannel {
	chanMu.Lock()
	defer chanMu.Unlock()
	return w.dc
}

func (m *Mux) use(w *way, dc *webrtc.DataChannel) {
	chanMu.Lock()
	taken := w.dc != nil
	if !taken {
		w.dc = dc
	}
	chanMu.Unlock()
	if taken {
		return
	}
	dc.SetBufferedAmountLowThreshold(maxQueued / 2)
	dc.OnBufferedAmountLow(func() {
		select {
		case w.room <- struct{}{}:
		default:
		}
	})
	dc.OnOpen(func() {
		m.wmu.Lock()
		defer m.wmu.Unlock()
		if w.isDead() || m.out != nil {
			return
		}
		w.note()
		m.signal(signal{ID: w.id, Go: true})
		m.out = w
		m.o.Log("%s route in use, %s", map[bool]string{false: "direct", true: "short"}[w.relayed.Load()], w.between())
		go m.watch(w)
		if m.o.Changed != nil {
			m.o.Changed(true)
		}
	})
	dc.OnClose(func() { m.fail(w) })
	dc.OnMessage(func(x webrtc.DataChannelMessage) { m.receive(w, x.Data) })
}

func (m *Mux) receive(w *way, b []byte) {
	if len(b) == 0 || len(w.part)+len(b) > maxMessage {
		m.fail(w)
		return
	}
	w.part = append(w.part, b[1:]...)
	if b[0]&flagLast == 0 {
		return
	}
	x := message{ws.OpBinary, w.part}
	if b[0]&flagText != 0 {
		x.op = ws.OpText
	}
	w.part = nil
	select { // everything that was sent over the server before the change comes first
	case <-w.open:
	case <-w.dead:
		return
	case <-m.done:
		return
	}
	if w.isDead() {
		return
	}
	select {
	case m.in <- x:
	case <-w.dead:
	case <-m.done:
	}
}

// watch leaves a direct way that is open but carries nothing. Small packets, such as the ones that keep it open, can pass
// where full ones do not: a VPN with a small packet size is enough. What was sent counts as waiting until the other side has
// confirmed it.
func (m *Mux) watch(w *way) {
	t := time.NewTicker(stalled / 12)
	defer t.Stop()
	waiting, since := uint64(0), time.Now()
	for {
		select {
		case <-w.dead:
			return
		case <-t.C:
		}
		n, sent := w.dc.BufferedAmount(), w.sent.Load()
		done := sent - min(n, sent) // bytes that have arrived
		if n == 0 || done != waiting {
			waiting, since = done, time.Now()
			continue
		}
		if time.Since(since) > stalled {
			m.o.Log("direct route is stuck: %d bytes waiting for %s, %s", n, time.Since(since).Round(100*time.Millisecond), w.between())
			m.mu.Lock()
			m.stuck = true
			m.mu.Unlock()
			m.fail(w)
			return
		}
	}
}

// note keeps up with whether the packets go through the relay: a better way may turn up later.
func (w *way) note() {
	s := w.pc.SCTP()
	if s == nil || s.Transport() == nil || s.Transport().ICETransport() == nil {
		return
	}
	set := func(p *webrtc.ICECandidatePair) {
		if p != nil {
			w.relayed.Store(p.Local.Typ == webrtc.ICECandidateTypeRelay || p.Remote.Typ == webrtc.ICECandidateTypeRelay)
		}
	}
	t := s.Transport().ICETransport()
	t.OnSelectedCandidatePairChange(set)
	if p, err := t.GetSelectedCandidatePair(); err == nil {
		set(p)
	}
}

// between names the two addresses in use, for the log.
func (w *way) between() string {
	if s := w.pc.SCTP(); s != nil && s.Transport() != nil && s.Transport().ICETransport() != nil {
		if p, err := s.Transport().ICETransport().GetSelectedCandidatePair(); err == nil && p != nil {
			return fmt.Sprintf("%s:%d to %s:%d", p.Local.Address, p.Local.Port, p.Remote.Address, p.Remote.Port)
		}
	}
	return "addresses unknown"
}

func (w *way) isDead() bool {
	select {
	case <-w.dead:
		return true
	default:
		return false
	}
}

func (w *way) write(op int, data []byte) error {
	gone := errors.New("the direct route ended")
	kind := byte(0)
	if op == ws.OpText {
		kind = flagText
	}
	buf := make([]byte, 0, chunkSize+1)
	for {
		n := min(chunkSize, len(data))
		k := kind
		if n == len(data) {
			k |= flagLast
		}
		buf = append(append(buf[:0], k), data[:n]...)
		for w.dc.BufferedAmount() > maxQueued {
			select {
			case <-w.room:
			case <-w.dead:
				return gone
			case <-time.After(250 * time.Millisecond): // in case the notice was missed
			}
		}
		if w.isDead() {
			return gone
		}
		w.sent.Add(uint64(len(buf)))
		if err := w.dc.Send(buf); err != nil {
			return err
		}
		if data = data[n:]; len(data) == 0 {
			return nil
		}
	}
}

func (w *way) close() {
	w.deadOnce.Do(func() { close(w.dead) })
	_ = w.pc.Close()
	chanMu.Lock()
	undo := w.undo
	w.undo = func() {}
	chanMu.Unlock()
	undo()
}
