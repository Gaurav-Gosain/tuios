package session

import (
	"context"
	"sync"
	"time"

	"tuios.dev/trp/transport"
)

// Pacer settings. The pacer starts slow and doubles its rate each round while
// the path shows no queue. In steady state it grows by PacerGrow per round.
// Above 85% of the knee it grows by 1% per round.
// When even the lowest round trip time of a round is more than the target
// above the path's lowest, a queue stands on the path: the rate drops to
// PacerShare of the goodput the lane measured in that round.
//
// The knee is the goodput where a queue first stands. A cut records it only
// when the pacer itself held the lane back in that round and the queue had
// cleared since the cut before. Otherwise the round measured the carrier's
// own window or the drain of an earlier burst, and a knee that low would hold
// growth at 1% per round far below the link.
//
// One round over the target is often noise: the RTT sample carries the
// peer's ack delay and scheduler jitter. So the pacer cuts at once only on
// strong evidence: in startup when the carrier, not the pacer, held the lane
// back, or near the best goodput the path carried with no queue (the peak).
// Otherwise the queue must last pacerQueueRun rounds. A lasting queue far
// below the peak means the path got slower, and the peak drops to it.
//
// A busy CPU looks like a slow path. A round in which the scheduler held the
// sender back measures low goodput, and the late reading of acks inflates its
// RTT. A knee from such a round holds the lane far below the link. So the
// pacer checks each round against its own timing:
//   - The pacer limited a round only when the sender used at least pacerUsed
//     of the bytes the rate allowed. A round the sender could not fill never
//     raises the peak. A cut after startup from such a round starts from the
//     rate, not from that round's goodput. A cut in startup never starts
//     below half the peak, as in slow start.
//   - A round gives a queue verdict only on RTT samples that changed since the
//     last read, so a stale sample from before a stall does not count again.
//     One fresh sample under the target shows no queue. A queue needs
//     pacerQueueSamples fresh samples, or fewer when RTTStats.Every says the
//     feed cannot give that many in a round: the TCP carrier takes one ping
//     sample per round trip. A round stays open until it has the samples it
//     needs, up to pacerMaxRound. Wait wakes at least every pacerSampleEvery
//     to read them. A round with fewer than pacerQueueSamples samples is weak
//     evidence: one sample can land behind a burst. So a queue from such
//     rounds must last pacerQueueRun rounds before a cut.
//   - A cut sets the knee and lowers the peak only from a round the pacer
//     limited and whose timers all fired within the queue target. A late
//     timer shows scheduler delay, and the acks of that round saw it too.
//   - A timer that fires later than the queue target shows a stall. The next
//     fresh sample does not count, because its round trip spans the stall.
//     The TCP carrier has one ping in flight, so that sample holds the whole
//     stall.
//   - A cut from a round with a late timer does not end startup. The sender
//     stalled, so the round proves nothing about the path.
//   - A weak round whose queue is at most twice the target does not set the
//     knee or lower the peak. On a loaded machine the scheduler runs each end
//     a few milliseconds late, and the TCP carrier's one ping per round shows
//     that as a small queue. Two such rounds in a row still cut the rate, but
//     a knee from them would hold the lane at 1% growth below the link, and
//     each later cut from noise would lower it again.
const (
	PacerShare        = 0.7
	PacerGrow         = 1.08
	pacerStartRate    = 256 << 10
	pacerMinRate      = 64 << 10
	pacerMaxRate      = 1 << 30
	pacerMinRound     = 25 * time.Millisecond
	pacerMinTarget    = 5 * time.Millisecond
	pacerBurst        = 5 * time.Millisecond
	pacerHoldRounds   = 2
	pacerNearCap      = 0.85
	pacerProbeGrow    = 1.01
	pacerQueueRun     = 2
	pacerSampleEvery  = 10 * time.Millisecond
	pacerQueueSamples = 3
	pacerMaxRound     = time.Second
	pacerUsed         = 0.8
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
	queuedN  int
	peak     float64
	draining bool

	lastRTT transport.RTTStats
	samples int
	late    time.Duration
	skip    bool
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
		wait := min(time.Duration((float64(n)-p.tokens)/p.rate*float64(time.Second)), pacerSampleEvery)
		p.mu.Unlock()
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		case <-t.C:
			p.mu.Lock()
			late := p.now().Sub(now.Add(wait))
			p.late = max(p.late, late)
			if late > max(pacerMinTarget, p.minRTT/8) {
				p.skip = true
			}
			p.mu.Unlock()
		}
	}
}

func (p *Pacer) sample(st transport.RTTStats) {
	if st == p.lastRTT {
		return
	}
	p.lastRTT = st
	if st.Latest > 0 && p.skip {
		p.skip = false
	} else if st.Latest > 0 {
		p.samples++
		if p.roundMin == 0 || st.Latest < p.roundMin {
			p.roundMin = st.Latest
		}
	}
	if st.Min > 0 && (p.minRTT == 0 || st.Min < p.minRTT) {
		p.minRTT = st.Min
	}
}

func (p *Pacer) queueSamples(round time.Duration) int {
	if p.lastRTT.Every <= 0 {
		return pacerQueueSamples
	}
	return min(max(int(round/p.lastRTT.Every), 1), pacerQueueSamples)
}

func (p *Pacer) step(now time.Time) {
	elapsed := now.Sub(p.round)
	round := max(p.minRTT, pacerMinRound)
	if elapsed < round {
		return
	}
	target := max(pacerMinTarget, p.minRTT/8)
	known := p.roundMin > 0 && p.minRTT > 0
	queued := known && p.roundMin-p.minRTT > target
	if elapsed < pacerMaxRound && (!known || queued && p.samples < p.queueSamples(round)) {
		return
	}
	p.goodput = p.sent / elapsed.Seconds()
	used := p.sent / (p.rate * elapsed.Seconds())
	limited := p.blocked && used >= pacerUsed
	trusted := limited && p.late <= target
	stalled := p.late > target
	weak := p.samples < pacerQueueSamples
	marginal := weak && p.roundMin-p.minRTT <= 2*target
	p.round, p.sent, p.blocked, p.roundMin, p.samples, p.late = now, 0, false, 0, 0, 0
	if queued {
		p.queuedN++
	} else {
		p.queuedN = 0
		p.draining = false
		if limited {
			p.peak = max(p.peak, p.goodput)
		}
	}
	if p.hold > 0 {
		p.hold--
		if queued {
			return
		}
		p.hold = 0
	}
	switch {
	case queued && p.queuedN < pacerQueueRun && (weak || !(p.startup && !limited) && (p.peak == 0 || p.goodput < pacerNearCap*p.peak)):
	case queued:
		base := p.rate
		switch {
		case p.startup:
			base = min(base, max(p.goodput, p.peak/2))
		case limited:
			base = min(base, p.goodput)
		}
		p.rate = PacerShare * base
		if p.goodput > 0 && trusted && !p.draining && !marginal {
			p.capEst = p.goodput
			if p.goodput < pacerNearCap*p.peak {
				p.peak = p.goodput
			}
		}
		p.draining = true
		if !stalled {
			p.startup = false
		}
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
