package session

import (
	"context"
	"sync"
	"time"

	"tuios.dev/trp/transport"
)

const (
	pacerStartRate = 256 << 10
	pacerMinRate   = 16 << 10
	pacerSlowRate  = 64 << 10
	pacerMaxRate   = 1 << 30
	pacerMinRound  = 25 * time.Millisecond
	pacerMaxRound  = time.Second
	pacerMinTarget = 5 * time.Millisecond
	pacerMaxTarget = 25 * time.Millisecond
	pacerFarTarget = 12 * time.Millisecond
	pacerPoll      = 10 * time.Millisecond
	pacerBurst     = 5 * time.Millisecond
	pacerMinBurst  = 32 << 10
	pacerPacket    = 1250
	pacerChunk     = 2 * time.Millisecond
	pacerSamples   = 3
	pacerGrow      = 1.08
	pacerProbe     = 1.01
	pacerShare     = 0.9
	pacerDrain     = 0.25
	pacerFlat      = 3
	pacerEase      = 0.7
	pacerFar       = 0.7
	pacerMaxNoise  = 16 * time.Millisecond
	pacerLoss      = 0.05
	pacerCheck     = 10 * time.Second
	pacerRecent    = 5 * time.Second
)

// Pacer holds the bulk lane of one connection under the rate the link
// carries, so files, images and forwards never fill the path's queue in front
// of keystrokes. quic-go has no stream priorities, so the lane is paced in the
// application. Interactive streams never go through a Pacer.
//
// It is a delay-based controller in the style of LEDBAT++ and Copa. The signal
// is the connection's round trip time, so it needs no help from the receiver.
//
// The bulk streams of one connection share the rate. Each gets a Pacer of its
// own, and the stream that sent the least goes next, so a stream of small
// writes and one of large writes get the same share.
//
// The pacer starts slow and doubles its rate each round while
// the path shows no queue. A round is one round trip, and at least
// pacerMinRound. After the first queue the rate grows by pacerGrow per round,
// and by pacerProbe near the rate the link carried last (the knee).
//
// A queue shows when even the lowest round trip of a round is more than the
// target above the base delay of the path. One late sample is often noise, so
// a round with fewer than pacerSamples samples needs a second such round.
// A short buffer can drop packets at half the target. Loss alone can also
// come from the radio, so it only lowers the threshold.
//
// The delay can be this lane's own queue, or it can belong to the path: a
// longer route, a relay with jitter, the queue of another flow. A cut clears
// only the first. So each queue starts a drain. The lane sends a quarter of
// what the link carried and watches the delay:
//   - The delay falls to the base. The queue was ours. The lane goes on at
//     pacerShare of what the link carried.
//   - The delay stays flat for pacerFlat rounds while the rate halves in each.
//     A queue of ours cannot do that, so the delay is the path's own and
//     becomes the base. If the delay did not fall at all, the lane goes on at
//     its old rate.
//   - The delay grows. The link got slower than the drain, so the rate halves
//     and the drain goes on.
//
// Jitter needs more care, since a relay that keeps packets in order holds a
// dense flow longer than a sparse one. So for a small delay the lane only goes
// down to pacerEase, which clears a small queue and hardly changes the jitter.
// A delay that stays is noise: it adds to the target, up to pacerMaxNoise. The
// same holds for a small delay that shows at a rate under pacerFar of the peak,
// since the link carried more than that.
//
// So a wrong guess costs a few rounds and leaves little behind. The base
// falls at once on a lower sample. After pacerCheck the noise goes, and a base
// that a drain raised is checked with a new drain, since a flow that held the
// queue may be gone.
//
// A sample tells the delay at the time its packet left. The pacer ignores the
// samples of packets from before the last change of phase.
//
// A busy CPU looks like a slow path. A timer that fires later than the target
// shows a stall: the next sample does not count, and what the lane carried in
// that round says nothing about the link. On a path with a round trip under
// pacerMinTarget the same holds for a small queue in a round that did not use
// the rate: the CPU held the lane back, not the link.
//
// The TCP carrier has one ping out at a time. The age of that ping is a lower
// bound for the round trip, so a deep queue shows before the answer comes. A
// small age counts only in a round without a finished sample.
type Pacer struct {
	*pace
	sent float64
}

type pace struct {
	rtt func() transport.RTTStats
	now func() time.Time

	mu      sync.Mutex
	waiting []*turn
	served  float64

	paceState
}

// Only the link estimates expire. Streams keep their place in line.
type paceState struct {
	rate   float64
	tokens float64
	last   time.Time
	knee   float64
	peak   float64
	best   float64
	cuts   int
	start  bool

	stats     transport.RTTStats
	low, base time.Duration
	noise     time.Duration
	raised    time.Time
	since     time.Time
	skip      bool

	round   round
	before  time.Duration
	queued  int
	goodput float64
	drain   drain
}

type round struct {
	at         time.Time
	sent       float64
	held       bool
	stuck      time.Duration
	late       time.Duration
	min        time.Duration
	samples    int
	pkts, lost uint64
}

type drain struct {
	on      bool
	ours    bool
	stalled bool
	small   bool
	back    float64
	carried float64
	at      time.Time
	sent    float64
	top     time.Duration
	last    time.Duration
	flat    int
	low     time.Duration
}

type turn struct {
	p    *Pacer
	wake chan struct{}
}

// NewPacer returns a pacer that reads the connection's round trip times from
// rtt, usually Conn.RTTStats.
func NewPacer(rtt func() transport.RTTStats) *Pacer {
	return &Pacer{pace: &pace{rtt: rtt, now: time.Now, paceState: initialPace(time.Now())}}
}

func initialPace(now time.Time) paceState {
	return paceState{rate: pacerStartRate, tokens: 2 * pacerPacket, last: now, since: now, round: round{at: now}, start: true}
}

var paces struct {
	sync.Mutex
	m map[transport.Conn]*pace
}

// PacerFor returns a pacer for a bulk stream on c. All bulk streams of one
// connection share one rate: with a rate each, one stream could not tell the
// queue of the others from the delay of the path. The state goes away with the
// connection.
func PacerFor(c transport.Conn) *Pacer {
	paces.Lock()
	defer paces.Unlock()
	if s := paces.m[c]; s != nil {
		return &Pacer{pace: s}
	}
	p := NewPacer(c.RTTStats)
	if c.Context().Err() != nil {
		return p
	}
	if paces.m == nil {
		paces.m = map[transport.Conn]*pace{}
	}
	paces.m[c] = p.pace
	context.AfterFunc(c.Context(), func() {
		paces.Lock()
		delete(paces.m, c)
		paces.Unlock()
	})
	return p
}

// PacerStatsFor returns the state of the bulk streams that PacerFor paces to
// the remote address of c, or false when none of them sent in the last
// seconds. A copy uses several connections, so the rates add up.
func PacerStatsFor(c transport.Conn) (PacerStats, bool) {
	remote := c.RemoteAddr().String()
	paces.Lock()
	var found []*pace
	for k, s := range paces.m {
		if k.RemoteAddr().String() == remote {
			found = append(found, s)
		}
	}
	paces.Unlock()
	var sum PacerStats
	for _, s := range found {
		st := (&Pacer{pace: s}).Stats()
		if time.Since(st.At) > pacerRecent || st.MinRTT == 0 {
			continue
		}
		if sum.MinRTT == 0 || st.MinRTT < sum.MinRTT {
			sum.MinRTT = st.MinRTT
		}
		sum.Rate += st.Rate
		sum.Goodput += st.Goodput
		sum.Cuts += st.Cuts
		sum.Slack = max(sum.Slack, st.Slack)
		sum.Startup = sum.Startup || st.Startup
		if st.At.After(sum.At) {
			sum.At = st.At
		}
	}
	return sum, !sum.At.IsZero()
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
	return PacerStats{Rate: p.rate, Goodput: p.goodput, MinRTT: p.low, Slack: p.base + p.noise - p.low, Startup: p.start, Cuts: p.cuts, At: p.last}
}

func (p *pace) stream() *Pacer { return &Pacer{pace: p} }

func (p *pace) chunk() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return min(max(int(p.rate*pacerChunk.Seconds()), pacerPacket), pacedChunk)
}

func (p *pace) wrote(n int, d time.Duration) {
	if d < time.Millisecond {
		return
	}
	p.mu.Lock()
	now := p.now()
	if now.Sub(p.last) < pacerCheck {
		// A blocked reply smaller than one packet says little about capacity.
		if n >= pacerPacket {
			p.round.stuck += d
		}
		p.last = now
	}
	p.mu.Unlock()
}

// Wait blocks until n more bytes may go on the bulk lane.
func (p *Pacer) Wait(ctx context.Context, n int) error {
	st := p.rtt()
	p.mu.Lock()
	p.sent = max(p.sent, p.served)
	var t *turn
	for {
		if p.first(t, p) {
			now := p.now()
			if now.Sub(p.last) >= pacerCheck {
				p.paceState = initialPace(now)
			}
			p.sample(now, st)
			p.step(now)
			wait := p.take(now, n)
			if wait <= 0 {
				p.served = p.sent
				p.sent += float64(n)
				p.leave(t)
				p.mu.Unlock()
				return nil
			}
			if t == nil {
				t = p.join(p)
			}
			p.mu.Unlock()
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				p.mu.Lock()
				p.leave(t)
				p.mu.Unlock()
				return ctx.Err()
			case <-timer.C:
			}
			woke := p.now()
			st = p.rtt()
			p.mu.Lock()
			late := woke.Sub(now.Add(wait))
			p.round.late = max(p.round.late, late)
			if late > p.target() {
				p.skip = true
			}
			continue
		}
		if t == nil {
			t = p.join(p)
		}
		p.mu.Unlock()
		select {
		case <-ctx.Done():
			p.mu.Lock()
			p.leave(t)
			p.mu.Unlock()
			return ctx.Err()
		case <-t.wake:
		}
		st = p.rtt()
		p.mu.Lock()
	}
}

func (p *pace) first(t *turn, me *Pacer) bool {
	for _, w := range p.waiting {
		if w == t {
			continue
		}
		if w.p.sent < me.sent || t == nil && w.p.sent == me.sent {
			return false
		}
	}
	return true
}

func (p *pace) join(me *Pacer) *turn {
	t := &turn{p: me, wake: make(chan struct{}, 1)}
	p.waiting = append(p.waiting, t)
	return t
}

func (p *pace) leave(t *turn) {
	var next *turn
	keep := p.waiting[:0]
	for _, w := range p.waiting {
		if w == t {
			continue
		}
		keep = append(keep, w)
		if next == nil || w.p.sent < next.p.sent {
			next = w
		}
	}
	clear(p.waiting[len(keep):])
	p.waiting = keep
	if next != nil {
		select {
		case next.wake <- struct{}{}:
		default:
		}
	}
}

func (p *pace) take(now time.Time, n int) time.Duration {
	p.tokens += max(now.Sub(p.last), 0).Seconds() * p.rate
	p.last = now
	burst := max(p.rate*pacerBurst.Seconds(), min(pacerMinBurst, 4*p.rate*pacerBurst.Seconds()), 2*pacerPacket)
	// Let small writes use credit saved while the peer accepts a file.
	// A large write already waiting when the path resets keeps the normal cap.
	if p.start && !p.drain.on && n <= pacerPacket {
		burst = max(burst, pacerMinBurst)
	}
	p.tokens = min(p.tokens, burst)
	if need := min(float64(n), burst); p.tokens < need {
		p.round.held = true
		return max(min(time.Duration((need-p.tokens)/p.rate*float64(time.Second)), pacerPoll), time.Microsecond)
	}
	p.tokens -= float64(n)
	p.round.sent += float64(n)
	return 0
}

func (p *pace) target() time.Duration {
	rate := p.rate
	if p.drain.on {
		rate = p.drain.carried
	}
	packets := time.Duration(2 * pacerPacket / max(rate, pacerMinRate) * float64(time.Second))
	return max(pacerMinTarget, min(p.base/8, pacerFarTarget), min(packets, pacerMaxTarget))
}

func (p *pace) sample(now time.Time, st transport.RTTStats) {
	fresh := st.Latest != p.stats.Latest && st.Latest > 0
	p.stats = st
	if st.Min > 0 && (p.low == 0 || st.Min < p.low) {
		p.low = st.Min
	}
	if !fresh {
		return
	}
	if p.base == 0 || st.Latest < p.base {
		if fell := p.base - st.Latest; p.noise > 0 && fell < pacerMinTarget {
			p.noise = min(p.noise+fell, pacerMaxNoise)
		} else {
			p.noise = 0
		}
		p.base = st.Latest
	}
	if p.skip {
		p.skip = false
		return
	}
	if now.Sub(p.since) < st.Latest {
		return
	}
	p.round.samples++
	if p.round.min == 0 || st.Latest < p.round.min {
		p.round.min = st.Latest
	}
}

func (p *pace) step(now time.Time) {
	r := p.round
	elapsed := now.Sub(r.at)
	if idle := now.Sub(p.last); idle > pacerMaxRound || idle < 0 || elapsed < 0 {
		if p.drain.on {
			p.rate, p.drain = min(p.drain.back, max(p.drain.carried, pacerMinRate)), drain{}
		}
		p.since, p.queued = now, 0
		p.next(now)
		return
	}
	if elapsed < max(p.base, pacerMinRound) {
		return
	}
	target := p.target()
	full := p.base + p.noise + target
	w := p.stats.Waiting
	if w > full && (r.samples == 0 || w > full+pacerMaxNoise) && w > r.min && !p.drain.on && now.Sub(p.since) >= w && r.late <= target {
		r.min, r.samples = w, pacerSamples
	}
	if d := &p.drain; d.on && w > d.last+target && now.Sub(p.since) >= w {
		d.last, d.flat, d.small = w, 0, false
		p.rate = max(p.rate/2, pacerMinRate/2)
		p.next(now)
		return
	}
	queued := r.samples > 0 && r.min > full
	if elapsed < pacerMaxRound && (r.samples == 0 || (queued || p.drain.on) && r.samples < p.need(elapsed)) {
		return
	}
	pkts, lost := p.stats.Sent-r.pkts, p.stats.Lost-r.lost
	// A short queue may empty between drops. Check the smoothed delay too.
	// QUIC can retract a loss when a late ACK arrives.
	lossy := r.pkts > 0 && p.stats.Lost > r.lost && lost > 2 && float64(lost) > pacerLoss*float64(pkts) &&
		max(r.min, p.stats.Smoothed) > p.base+p.noise+target/2
	p.next(now)
	if r.samples == 0 {
		return
	}
	p.goodput = r.sent / elapsed.Seconds()
	if p.drain.on {
		p.drained(now, elapsed, r, target)
		return
	}
	used := r.sent / (p.rate * elapsed.Seconds())
	limited := r.held && used >= 0.8
	stalled := r.late > target || !limited && p.base < pacerMinTarget && r.min <= full+target
	grew := max(r.min-p.before, 0)
	p.before = r.min
	switch {
	case used < 0.25 && r.stuck < elapsed/2:
		p.queued = 0
	case queued || lossy && r.held:
		p.queued++
		if r.samples < pacerSamples && p.queued < 2 {
			return
		}
		carried := r.sent / (elapsed + grew).Seconds()
		if stalled {
			carried = max(carried, 0.7*p.rate)
		}
		p.startDrain(now, drain{at: r.at, sent: r.sent, ours: lossy, stalled: stalled, small: r.min <= full+pacerMaxNoise, carried: min(carried, p.rate), top: r.min, last: r.min})
	case !p.raised.IsZero() && now.Sub(p.raised) > pacerCheck:
		p.noise, p.raised = 0, time.Time{}
		if p.base <= p.low+target {
			break
		}
		p.raised = now
		p.startDrain(now, drain{at: r.at, sent: r.sent, carried: p.rate, top: r.min, last: r.min})
	default:
		p.queued = 0
		p.grow(limited, r.samples, target)
	}
}

func (p *pace) setNoise(now time.Time, d time.Duration) {
	p.noise, p.raised = min(d, pacerMaxNoise), now
}

func (p *pace) next(now time.Time) {
	p.round = round{at: now, pkts: p.stats.Sent, lost: p.stats.Lost}
}

func (p *pace) need(elapsed time.Duration) int {
	if p.stats.Every <= 0 {
		return pacerSamples
	}
	return min(max(int(elapsed/p.stats.Every), 1), pacerSamples)
}

func (p *pace) grow(limited bool, samples int, target time.Duration) {
	if !limited {
		return
	}
	if !p.start {
		p.peak = max(p.peak, p.goodput)
	}
	switch {
	case p.start:
		p.rate *= 2
		if p.stats.Every > 0 {
			p.since = p.round.at
		}
	// On a long path a smaller excess would already have queued two
	// targets of data in a round. Require enough samples to rule that out.
	case p.rate > 1.25*p.knee || samples >= pacerSamples && (p.rate-p.knee)*float64(p.low) > p.knee*float64(2*target):
		p.knee = 0
		p.rate *= pacerGrow
	case p.rate >= pacerShare*p.knee:
		p.rate *= pacerProbe
	default:
		p.rate = min(p.rate*pacerGrow, max(pacerShare*p.knee, p.rate*pacerProbe))
	}
	p.rate = min(p.rate, pacerMaxRate)
}

func (p *pace) startDrain(now time.Time, d drain) {
	d.on, d.back = true, p.rate
	p.drain = d
	p.rate = max(pacerDrain*d.carried, pacerMinRate/2)
	if d.small {
		p.rate = max(pacerEase*d.carried, pacerMinRate/2)
	}
	p.tokens = min(p.tokens, 0)
	p.since, p.queued = now, 0
}

func (p *pace) drained(now time.Time, elapsed time.Duration, r round, target time.Duration) {
	d := &p.drain
	d.sent += r.sent
	switch {
	case r.min <= p.base+p.noise+target/2:
		ours := d.ours || d.top > p.base+p.noise+target
		if ours && d.small && !d.stalled && d.carried < pacerFar*p.peak {
			p.setNoise(now, d.top-p.base)
			p.peak, ours = d.carried, false
		}
		p.endDrain(now, ours)
	case r.min < d.last-elapsed/4:
		d.last, d.flat, d.low = r.min, 0, 0
	case r.min > d.last+target && p.rate > pacerMinRate:
		d.last, d.flat, d.low, d.small = r.min, 0, 0, false
		p.rate = max(p.rate/2, pacerMinRate/2)
	default:
		d.flat++
		if !d.small {
			p.rate = max(p.rate/2, pacerMinRate/2)
		}
		if d.low == 0 || r.min < d.low || r.min > d.last+target {
			d.low = r.min
		}
		d.last = max(d.last, r.min)
		switch {
		case d.flat < pacerFlat:
		case d.small && d.low <= p.base+pacerMaxNoise:
			fell := d.low-p.base < (d.top-p.base)/2
			if !fell {
				p.setNoise(now, d.low-p.base)
			}
			p.endDrain(now, d.ours || fell)
		case d.small:
			d.small, d.flat = false, 0
		default:
			p.base, p.noise, p.raised = d.low, 0, now
			p.endDrain(now, d.ours || d.top > p.base+target)
		}
	}
}

func (p *pace) endDrain(now time.Time, ours bool) {
	d := p.drain
	p.rate = d.back
	if ours {
		round := max(p.base, pacerMinRound)
		if busy := now.Sub(d.at) - 2*round; busy > 4*round && !d.stalled {
			d.carried = min(d.carried, d.sent/busy.Seconds())
		}
		p.best = max(p.best, d.carried)
		p.rate = max(pacerShare*d.carried, pacerMinRate, min(p.best/4, pacerSlowRate))
		p.cuts++
		if !d.stalled {
			if p.start || !d.small {
				p.peak = d.carried
			}
			p.start, p.knee = false, d.carried
		}
	}
	p.since, p.before, p.drain = now, p.base, drain{}
}
