package session

import (
	"context"
	"math"
	"net"
	"runtime"
	"sync"
	"time"
	"weak"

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
//   - A round in which the lane mostly had nothing to send says nothing, so
//     the few bytes of a reply cannot cut the rate of the copy that follows.
//   - A cut from a round with a late timer does not end startup. The sender
//     stalled, so the round proves nothing about the path.
//   - A weak round whose queue is at most twice the target does not set the
//     knee or lower the peak. On a loaded machine the scheduler runs each end
//     a few milliseconds late, and the TCP carrier's one ping per round shows
//     that as a small queue. Two such rounds in a row still cut the rate, but
//     a knee from them would hold the lane at 1% growth below the link, and
//     each later cut from noise would lower it again.
//
// A long round trip is not always this lane's queue. The path can move to a
// longer route, a relay can add jitter, and another flow can fill the
// bottleneck. A cut does not clear such a delay, so a pacer that kept cutting
// would end at pacerMinRate and stay there. So each cut starts a run, which
// lasts until the rate is back near the rate of that cut:
//   - A run that falls under pacerRunFall of its first rate, or to the lowest
//     rate, becomes a test. The lane goes down to pacerRunShare of what the
//     path carried and waits until a queue of its own has drained.
//   - Then it counts pacerRunRounds rounds. Two queued rounds show that the
//     delay is the path's own. The pacer takes the longest delay as the slack
//     of the path, adds it to the target, and takes the cuts of the run back.
//   - A delay that grows, or a rate the path did not carry, is a real queue.
//     The wait starts again and the cuts go on.
//   - The slack halves every pacerSlackHalf, so the pacer finds a real queue
//     again on a path that got better.
//   - Within pacerKneeHold a cut never lowers the knee twice. Cuts from noise
//     would lower it step by step.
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
	pacerSlackHalf    = 10 * time.Second
	pacerRunRounds    = 8
	pacerRunDrain     = 3
	pacerRunRate      = 0.95
	pacerRunFall      = 0.6
	pacerKneeHold     = 5 * time.Second
	pacerRunShare     = 0.25
	pacerMinChunk     = 2400
	pacerRecent       = 5 * time.Second
)

// Pacer holds the bulk lane of one connection under the measured goodput,
// so files, images and forwards never fill the path's queue in front of
// keystrokes. quic-go has no stream priorities, so the lane is paced in the
// application. Interactive streams never go through a Pacer.
//
// It is a delay-based controller in the style of LEDBAT (RFC 6817). The
// signal is the connection's round trip time, so it needs no help from the
// receiver.
//
// Pacers that PacerFor made for one remote machine share their state, since
// their streams queue at the same bottleneck. Each reads the round trip times
// of its own connection.
type Pacer struct {
	rtt     func() transport.RTTStats
	lastRTT transport.RTTStats
	*pace
}

type pace struct {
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

	every   time.Duration
	latest  time.Duration
	samples int
	late    time.Duration
	skip    bool

	writers int
	freeAt  time.Time
	idle    time.Duration

	slack  time.Duration
	run    cutRun
	kneeAt time.Time
}

type cutRun struct {
	at, since          time.Time
	excess             time.Duration
	rate, capEst, peak float64
	low, back          float64
	test               bool
	startup            bool
	rounds, queued     int
	worst              time.Duration
}

// NewPacer returns a pacer that reads the connection's round trip times from
// rtt, usually Conn.RTTStats.
func NewPacer(rtt func() transport.RTTStats) *Pacer {
	now := time.Now()
	return &Pacer{rtt: rtt, pace: newPace(now)}
}

func newPace(now time.Time) *pace {
	return &pace{now: time.Now, rate: pacerStartRate, last: now, round: now, startup: true}
}

var paces struct {
	sync.Mutex
	m map[string]weak.Pointer[pace]
}

func paceKey(c transport.Conn) string {
	addr := c.RemoteAddr().String()
	if host, _, err := net.SplitHostPort(addr); err == nil {
		return host
	}
	return addr
}

// PacerStatsFor returns the state of the bulk streams that PacerFor paces to
// the remote machine of c, or false when none of them sent in the last
// seconds.
func PacerStatsFor(c transport.Conn) (PacerStats, bool) {
	paces.Lock()
	s := paces.m[paceKey(c)].Value()
	paces.Unlock()
	if s == nil {
		return PacerStats{}, false
	}
	st := (&Pacer{pace: s}).Stats()
	return st, time.Since(st.At) < pacerRecent
}

// PacerFor returns a pacer for a bulk stream on c. All bulk streams to one
// remote machine share one rate, over every connection to it. With a rate
// each, one stream could not tell the queue of the others from the delay of
// the path. The state goes away with its last stream.
func PacerFor(c transport.Conn) *Pacer {
	key := paceKey(c)
	paces.Lock()
	defer paces.Unlock()
	if s := paces.m[key].Value(); s != nil {
		return &Pacer{rtt: c.RTTStats, pace: s}
	}
	s := newPace(time.Now())
	w := weak.Make(s)
	if paces.m == nil {
		paces.m = map[string]weak.Pointer[pace]{}
	}
	paces.m[key] = w
	runtime.AddCleanup(s, func(key string) {
		paces.Lock()
		if paces.m[key] == w {
			delete(paces.m, key)
		}
		paces.Unlock()
	}, key)
	return &Pacer{rtt: c.RTTStats, pace: s}
}

// PacerStats is a snapshot of a Pacer.
type PacerStats struct {
	Rate    float64
	Goodput float64
	MinRTT  time.Duration
	// Slack is the delay above MinRTT that the pacer found is not its own
	// queue.
	Slack   time.Duration
	Startup bool
	Cuts    int
	// At is when a stream last asked to send.
	At time.Time
}

// Stats returns the pacer's state now.
func (p *Pacer) Stats() PacerStats {
	p.mu.Lock()
	defer p.mu.Unlock()
	return PacerStats{Rate: p.rate, Goodput: p.goodput, MinRTT: p.minRTT, Slack: p.slack, Startup: p.startup, Cuts: p.cuts, At: p.last}
}

func (p *pace) chunk() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return min(max(int(p.rate/100), pacerMinChunk), pacedChunk)
}

func (p *pace) begin() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.writers == 0 && !p.freeAt.IsZero() {
		p.idle += p.now().Sub(p.freeAt)
	}
	p.writers++
}

func (p *pace) end() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.writers--; p.writers == 0 {
		p.freeAt = p.now()
	}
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
	p.every = st.Every
	if st.Min > 0 && (p.minRTT == 0 || st.Min < p.minRTT) {
		p.minRTT = st.Min
	}
	if st.Latest == p.latest {
		return
	}
	p.latest = st.Latest
	if st.Latest > 0 && p.skip {
		p.skip = false
	} else if st.Latest > 0 {
		p.samples++
		if p.roundMin == 0 || st.Latest < p.roundMin {
			p.roundMin = st.Latest
		}
	}
}

func (p *pace) queueSamples(round time.Duration) int {
	if p.every <= 0 {
		return pacerQueueSamples
	}
	return min(max(int(round/p.every), 1), pacerQueueSamples)
}

func (p *pace) step(now time.Time) {
	elapsed := now.Sub(p.round)
	round := max(p.minRTT, pacerMinRound)
	if elapsed < round {
		return
	}
	target := max(pacerMinTarget, p.minRTT/8)
	known := p.roundMin > 0 && p.minRTT > 0
	excess := p.roundMin - p.minRTT
	queued := known && excess > target+p.slack
	if elapsed < pacerMaxRound && (!known || queued && p.samples < p.queueSamples(round)) {
		return
	}
	if p.idle > elapsed/2 {
		p.round, p.sent, p.blocked, p.roundMin, p.samples, p.late, p.idle = now, 0, false, 0, 0, 0, 0
		return
	}
	p.goodput = p.sent / elapsed.Seconds()
	used := p.sent / (p.rate * elapsed.Seconds())
	limited := p.blocked && used >= pacerUsed
	trusted := limited && p.late <= target
	stalled := p.late > target
	weak := p.samples < pacerQueueSamples
	marginal := weak && excess <= p.slack+2*target
	p.round, p.sent, p.blocked, p.roundMin, p.samples, p.late, p.idle = now, 0, false, 0, 0, 0, 0
	p.slack = time.Duration(float64(p.slack) * math.Exp2(-elapsed.Seconds()/pacerSlackHalf.Seconds()))
	if !p.run.at.IsZero() && known && p.judge(now, round, excess, target, queued, limited && !stalled) {
		return
	}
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
		if p.run.at.IsZero() {
			p.run = cutRun{at: now, since: now, excess: excess, rate: base, capEst: p.capEst, peak: p.peak, startup: p.startup}
			p.run.low = max(pacerRunShare*min(base, p.goodput), pacerMinRate)
		}
		p.rate = PacerShare * base
		if !p.run.test && (base < pacerRunFall*p.run.rate || base <= pacerMinRate) {
			p.run.test, p.run.back, p.run.since = true, p.rate, now
			p.rate = min(p.rate, p.run.low)
		}
		if p.goodput > 0 && trusted && !p.draining && !marginal && (p.goodput > p.capEst || now.Sub(p.kneeAt) > pacerKneeHold) {
			p.kneeAt = now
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

func (p *pace) judge(now time.Time, round, excess, target time.Duration, queued, carried bool) bool {
	r := &p.run
	if !r.test {
		if p.rate >= pacerRunRate*r.rate {
			*r = cutRun{}
		}
		return false
	}
	if queued && (!carried && p.rate > pacerMinRate || excess > r.excess+target) {
		r.since, r.excess = now, max(excess, r.excess)
		r.rounds, r.queued, r.worst = 0, 0, 0
		return false
	}
	if now.Sub(r.since) < pacerRunDrain*r.excess+round+2*p.every {
		return false
	}
	r.rounds++
	if queued {
		r.queued++
		r.worst = max(r.worst, excess)
	}
	if r.queued >= pacerQueueRun {
		p.slack = max(p.slack, r.worst)
		p.rate, p.capEst, p.peak, p.startup = max(p.rate, r.rate), r.capEst, r.peak, r.startup
		p.queuedN, p.hold, p.draining, p.run = 0, 0, false, cutRun{}
		return true
	}
	if r.rounds < pacerRunRounds {
		return true
	}
	p.rate = max(p.rate, r.back)
	*r = cutRun{}
	return false
}
