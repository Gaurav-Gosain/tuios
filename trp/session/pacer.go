package session

import (
	"context"
	"sync"
	"time"

	"tuios.dev/trp/transport"
)

// Pacer settings. The pacer starts slow and doubles its rate each round while
// the path shows no queue. In steady state it grows by PacerGrow per round.
// Above 85% of the goodput measured at the last cut it grows by 1% per round.
// When even the lowest round trip time of a round is more than the target
// above the path's lowest, a queue stands on the path: the rate drops to
// PacerShare of the goodput the lane measured in that round.
const (
	PacerShare      = 0.7
	PacerGrow       = 1.08
	pacerStartRate  = 256 << 10
	pacerMinRate    = 64 << 10
	pacerMaxRate    = 1 << 30
	pacerMinRound   = 25 * time.Millisecond
	pacerMinTarget  = 5 * time.Millisecond
	pacerBurst      = 5 * time.Millisecond
	pacerHoldRounds = 2
	pacerNearCap    = 0.85
	pacerProbeGrow  = 1.01
)

// Pacer holds the bulk lane of one connection under the measured goodput,
// so files, images and forwards never fill the path's queue in front of
// keystrokes. quic-go has no stream priorities, so the lane is paced in the
// application. Interactive streams never go through a Pacer.
//
// It is a delay-based controller in the style of LEDBAT (RFC 6817). The
// signal is the connection's round trip time, so it needs no help from the
// receiver.
type Pacer struct {
	rtt func() transport.RTTStats
	now func() time.Time

	mu       sync.Mutex
	rate     float64
	tokens   float64
	last     time.Time
	round    time.Time
	sent     float64
	blocked  bool
	startup  bool
	roundMin time.Duration
	minRTT   time.Duration
	goodput  float64
	cuts     int
	hold     int
	capEst   float64
}

// NewPacer returns a pacer that reads the connection's round trip times from
// rtt, usually Conn.RTTStats.
func NewPacer(rtt func() transport.RTTStats) *Pacer {
	now := time.Now()
	return &Pacer{rtt: rtt, now: time.Now, rate: pacerStartRate, last: now, round: now, startup: true}
}

// PacerStats is a snapshot of a Pacer.
type PacerStats struct {
	Rate    float64
	Goodput float64
	MinRTT  time.Duration
	Startup bool
	Cuts    int
}

// Stats returns the pacer's state now.
func (p *Pacer) Stats() PacerStats {
	p.mu.Lock()
	defer p.mu.Unlock()
	return PacerStats{Rate: p.rate, Goodput: p.goodput, MinRTT: p.minRTT, Startup: p.startup, Cuts: p.cuts}
}

// Wait blocks until n more bytes may go on the bulk lane.
func (p *Pacer) Wait(ctx context.Context, n int) error {
	for {
		st := p.rtt()
		p.mu.Lock()
		now := p.now()
		p.sample(st)
		p.step(now)
		p.tokens += now.Sub(p.last).Seconds() * p.rate
		p.last = now
		burst := max(p.rate*pacerBurst.Seconds(), float64(32<<10))
		if p.tokens > burst {
			p.tokens = burst
		}
		if p.tokens >= float64(n) || p.tokens >= burst {
			p.tokens -= float64(n)
			p.sent += float64(n)
			p.mu.Unlock()
			return nil
		}
		p.blocked = true
		wait := time.Duration((float64(n) - p.tokens) / p.rate * float64(time.Second))
		p.mu.Unlock()
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		case <-t.C:
		}
	}
}

func (p *Pacer) sample(st transport.RTTStats) {
	if st.Latest > 0 && (p.roundMin == 0 || st.Latest < p.roundMin) {
		p.roundMin = st.Latest
	}
	if st.Min > 0 && (p.minRTT == 0 || st.Min < p.minRTT) {
		p.minRTT = st.Min
	}
}

func (p *Pacer) step(now time.Time) {
	elapsed := now.Sub(p.round)
	if elapsed < max(p.minRTT, pacerMinRound) {
		return
	}
	p.goodput = p.sent / elapsed.Seconds()
	limited := p.blocked
	rmin := p.roundMin
	p.round, p.sent, p.blocked, p.roundMin = now, 0, false, 0
	target := max(pacerMinTarget, p.minRTT/8)
	queued := rmin > 0 && p.minRTT > 0 && rmin-p.minRTT > target
	if p.hold > 0 {
		p.hold--
		if queued {
			return
		}
		p.hold = 0
	}
	switch {
	case queued:
		base := p.rate
		if p.goodput > 0 {
			base = min(base, p.goodput)
		}
		p.rate = PacerShare * base
		if p.goodput > 0 {
			p.capEst = p.goodput
		}
		p.startup = false
		p.cuts++
		p.hold = pacerHoldRounds
	case !limited:
	case p.startup:
		p.rate *= 2
	case p.capEst > 0 && p.rate >= pacerNearCap*p.capEst:
		p.rate *= pacerProbeGrow
	default:
		p.rate *= PacerGrow
	}
	p.rate = min(max(p.rate, pacerMinRate), pacerMaxRate)
}
