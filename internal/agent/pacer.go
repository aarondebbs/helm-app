package agent

import (
	"sync"
	"time"
)

// Pacer decides when the next picture may be sent. The helper only talks to the agent service over loopback, so how
// long a write takes says nothing about the real link: pictures would pile up in buffers on the way to the viewer and
// the screen would lag by seconds. The viewer therefore acknowledges every picture, and from those acknowledgements the
// Pacer learns two things: the link's own delay (floor) and how many bytes per second it carries (rate). It then keeps
// just enough bytes travelling to fill the link, plus queueTarget worth of queue. A big picture on a slow link takes
// longer to arrive, which is not a reason to send fewer pictures afterwards.
type Pacer struct {
	mu       sync.Mutex
	inflight int // bytes sent and not acknowledged
	pending  int // bytes expected from pictures still being compressed
	seq      int
	acked    int
	sent     map[int]sentFrame

	delivered   int64     // bytes acknowledged so far
	deliveredAt time.Time // when that last grew
	firstSent   time.Time // send time of the picture acknowledged last
	lastSent    time.Time

	floor   float64   // the link's own round trip, in seconds
	floorAt time.Time // when a picture last came close to it
	peak    float64   // best rate seen in a while, to tell a slower link from a longer one
	samples []rateSample
	guess   float64 // best rate seen while the link was not full: a lower bound
	cut     time.Time
	capable bool // the viewer has shown that it acknowledges
}

type sentFrame struct {
	at, firstSent, deliveredAt time.Time
	delivered                  int64
	bytes                      int
	idle                       bool // nothing else was travelling when it was sent
	full                       bool // it filled the link, so its rate is the link's rate
}

type rateSample struct {
	at   time.Time
	rate float64
}

const (
	queueTarget  = 0.08      // seconds of queue the Pacer accepts to keep the link busy
	startBytes   = 128 << 10 // allowed in flight before the link has been measured
	minBytes     = 16 << 10
	rateMemory   = 4 * time.Second
	floorMemory  = 6 * time.Second // measure the delay again when no picture has come close to it for this long
	lostAck      = 10 * time.Second
	maxInFlight  = 120
	unackedPause = 66 * time.Millisecond // pace for a viewer that never acknowledges
)

func NewPacer() *Pacer { return &Pacer{sent: map[int]sentFrame{}} }

// budget is how many bytes may be travelling at once.
func (p *Pacer) budget() int {
	r, known := p.rateLocked()
	if r == 0 {
		return startBytes
	}
	b := max(minBytes, int(r*(p.floor+queueTarget)))
	if !known {
		b = max(b, startBytes)
	}
	return b
}

// rateLocked is the link's rate in bytes per second. known is false while the link has never been filled, in which case
// the number is only a lower bound.
func (p *Pacer) rateLocked() (r float64, known bool) {
	for _, s := range p.samples {
		r = max(r, s.rate)
	}
	if r > 0 {
		return r, true
	}
	return p.guess, false
}

// Rate is the measured rate of the link in bytes per second; see rateLocked.
func (p *Pacer) Rate() (float64, bool) { p.mu.Lock(); defer p.mu.Unlock(); return p.rateLocked() }

// CanSend reports whether another picture may be started.
func (p *Pacer) CanSend(now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := p.seq - p.acked
	if !p.capable {
		if n < 3 {
			return true
		}
		// Either the first acknowledgements are still on their way, or this viewer does not send any.
		return now.Sub(p.sent[1].at) > 3*time.Second && now.Sub(p.lastSent) > unackedPause
	}
	if n == 0 {
		return p.pending < p.budget()
	}
	if f, ok := p.sent[p.acked+1]; ok && now.Sub(f.at) > lostAck {
		return now.Sub(p.lastSent) > unackedPause // an acknowledgement went missing; do not freeze the picture
	}
	if now.Sub(p.floorAt) > floorMemory {
		return false // let the link run empty once: the next picture travels alone and shows the real delay
	}
	return n < maxInFlight && p.inflight+p.pending < p.budget()
}

// Quiet reports whether the link has room to spare, for work that can wait such as sharpening.
func (p *Pacer) Quiet() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.inflight+p.pending < p.budget()/2
}

// Expect adds n bytes that are about to be sent; Sent takes them off again.
func (p *Pacer) Expect(n int) { p.mu.Lock(); p.pending += n; p.mu.Unlock() }

// Sent records a picture of n bytes (expected to be expected bytes) and returns its number.
func (p *Pacer) Sent(now time.Time, n, expected int) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	idle := p.inflight == 0
	if idle {
		p.firstSent, p.deliveredAt = now, now
	}
	p.seq++
	p.pending = max(0, p.pending-expected)
	full := p.inflight+n >= p.budget()
	p.inflight += n
	p.sent[p.seq] = sentFrame{at: now, firstSent: p.firstSent, deliveredAt: p.deliveredAt, delivered: p.delivered, bytes: n, idle: idle, full: full}
	p.lastSent = now
	return p.seq
}

// Ack records the viewer's acknowledgement of picture n, which also covers every earlier one.
func (p *Pacer) Ack(now time.Time, n int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.capable = true
	f, ok := p.sent[n]
	if !ok || n <= p.acked {
		return
	}
	for i := p.acked + 1; i <= n; i++ {
		p.inflight -= p.sent[i].bytes
		p.delivered += int64(p.sent[i].bytes)
		delete(p.sent, i)
	}
	p.acked = n
	p.deliveredAt, p.firstSent = now, f.at

	rtt := now.Sub(f.at).Seconds()
	switch {
	case p.floor == 0 || rtt < p.floor:
		p.floor, p.floorAt = rtt, now
	case rtt < p.floor*1.1+0.005:
		p.floorAt = now
	case f.idle && now.Sub(p.floorAt) > floorMemory:
		// Alone on the link: what is left after its own transmission is the delay, which
		// is higher than before when the route has become longer.
		if p.peak > 0 {
			p.floor = max(p.floor, rtt-float64(f.bytes)/p.peak)
		}
		p.floorAt, p.peak = now, p.peak*0.9
	}
	r0, _ := p.rateLocked()

	// Rate: bytes delivered since this picture was sent, over the time that took. A burst of acknowledgements must not
	// look faster than the pictures were sent, hence the longer of the two intervals.
	el := max(now.Sub(f.deliveredAt), f.at.Sub(f.firstSent)).Seconds()
	if el < 0.001 {
		el = 0.001
	}
	rate := float64(p.delivered-f.delivered) / el
	if own := rtt - p.floor; f.idle && f.bytes >= 8<<10 && own > 0.015 {
		rate = max(rate, float64(f.bytes)/own) // a lone picture: do not count the travelling time against the link
	}
	p.peak = max(p.peak, rate)
	if !f.full {
		p.guess = max(p.guess, rate)
		if r0 > 0 && rate <= r0 {
			return
		}
		if len(p.samples) == 0 {
			return
		}
	}
	if f.full && r0 > 0 && rtt-float64(f.bytes)/r0 > p.floor+0.3 && now.Sub(p.cut).Seconds() > rtt {
		p.samples, p.guess, p.cut = p.samples[:0], 0, now // the link has become slower: forget what it used to carry
	}
	keep := p.samples[:0]
	for _, s := range p.samples {
		if now.Sub(s.at) < rateMemory && s.rate > rate {
			keep = append(keep, s) // smaller older samples can never be the maximum again
		}
	}
	p.samples = append(keep, rateSample{now, max(rate, 8<<10)})
}

// InFlight is how many pictures are travelling, and Floor the link's own delay in milliseconds (0 until measured).
// Reroute forgets what was learned about the link, because the pictures now take another way. With lost, the pictures that
// were travelling will never be acknowledged.
func (p *Pacer) Reroute(lost bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.floor, p.floorAt, p.peak, p.samples, p.guess, p.cut = 0, time.Time{}, 0, nil, 0, time.Time{}
	if lost {
		p.acked, p.inflight, p.sent = p.seq, 0, map[int]sentFrame{}
	}
}

func (p *Pacer) InFlight() int  { p.mu.Lock(); defer p.mu.Unlock(); return p.seq - p.acked }
func (p *Pacer) Floor() float64 { p.mu.Lock(); defer p.mu.Unlock(); return p.floor * 1000 }
