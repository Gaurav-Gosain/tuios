package session

import (
	"math/rand/v2"
	"testing"
	"time"

	"tuios.dev/trp/transport"
)

type pacerLink struct {
	p                        *Pacer
	now                      time.Time
	rate                     float64
	base                     time.Duration
	feed                     time.Duration
	queue                    float64
	st                       transport.RTTStats
	next                     time.Time
	slowAt, slowFor, slowAdd time.Duration
	start                    time.Time

	queueSum   float64
	queueTicks int
	nsamples   int
	sentSum    float64

	noise func(n int) time.Duration
}

func newPacerLink(rate float64, base, feed time.Duration) *pacerLink {
	start := time.Unix(1000, 0)
	l := &pacerLink{rate: rate, base: base, feed: feed, now: start, start: start, next: start.Add(feed)}
	l.p = NewPacer(func() transport.RTTStats { return l.st })
	l.p.now = func() time.Time { return l.now }
	l.p.last, l.p.round = start, start
	return l
}

func (l *pacerLink) delay() time.Duration {
	return l.base + time.Duration(l.queue/l.rate*float64(time.Second))
}

func (l *pacerLink) run(d time.Duration) {
	const tick = time.Millisecond
	for end := l.now.Add(d); l.now.Before(end); {
		l.now = l.now.Add(tick)
		if !l.now.Before(l.next) {
			l.nsamples++
			rtt := l.delay() + time.Duration(l.nsamples%7)*10*time.Microsecond
			if l.slow() {
				rtt += l.slowAdd
			}
			if l.noise != nil {
				rtt += l.noise(l.nsamples)
			}
			l.st.Latest = rtt
			if l.st.Min == 0 || rtt < l.st.Min {
				l.st.Min = rtt
			}
			l.st.Smoothed = rtt
			l.next = l.now.Add(l.feed)
		}
		slow := l.slow()
		if !slow || l.now.Sub(l.start)%(4*tick) == 0 {
			p := l.p
			p.mu.Lock()
			if slow {
				p.late = max(p.late, l.slowAdd)
			}
			p.sample(p.rtt())
			p.step(l.now)
			p.tokens += l.now.Sub(p.last).Seconds() * p.rate
			p.last = l.now
			burst := max(p.rate*pacerBurst.Seconds(), float64(32<<10))
			p.tokens = min(p.tokens, burst)
			const chunk = 1 << 10
			for p.tokens >= chunk {
				p.tokens -= chunk
				p.sent += chunk
				l.sentSum += chunk
				l.queue += chunk
			}
			p.blocked = true
			p.mu.Unlock()
		}
		l.queue = max(0, l.queue-l.rate*tick.Seconds())
		l.queueSum += l.queue / l.rate
		l.queueTicks++
	}
}

func (l *pacerLink) slow() bool {
	off := l.now.Sub(l.start)
	return l.slowFor > 0 && off >= l.slowAt && off < l.slowAt+l.slowFor
}

func (l *pacerLink) meanQueue() time.Duration {
	if l.queueTicks == 0 {
		return 0
	}
	return time.Duration(l.queueSum / float64(l.queueTicks) * float64(time.Second))
}

// The pacer must find the link on each RTT feed a carrier can give it. The
// test steps the pacer on a fake clock against one bottleneck: a link with a
// FIFO queue in front of it. The feed takes a sample of the round trip every
// feed, as QUIC does from its acks and the TCP carrier from its pings. A
// sample jitters by tens of microseconds, as real ones do. The TCP feed here
// is the slowest one, a sample per 200 ms, so a round sees at most one fresh
// sample. A pacer that waits for more never cuts, and its rate stays above
// the link with a standing queue.
func TestPacerFindsTheLinkOnEachFeed(t *testing.T) {
	const link = 1 << 20
	for _, tc := range []struct {
		name  string
		feed  time.Duration
		every time.Duration
	}{
		{"quic acks", 2 * time.Millisecond, 0},
		{"quic slow acks", 20 * time.Millisecond, 0},
		{"tcp pings", 200 * time.Millisecond, 200 * time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := newPacerLink(link, 40*time.Millisecond, tc.feed)
			l.st.Every = tc.every
			l.run(20 * time.Second)
			l.queueSum, l.queueTicks = 0, 0
			l.run(20 * time.Second)
			st := l.p.Stats()
			t.Logf("rate %.0f KB/s, link %d KB/s, cuts %d, knee %.0f KB/s, peak %.0f KB/s, startup %v, mean queue %v",
				st.Rate/1024, link>>10, st.Cuts, l.p.capEst/1024, l.p.peak/1024, st.Startup, l.meanQueue())
			if st.Cuts == 0 {
				t.Fatalf("the pacer never cut on a %v feed", tc.feed)
			}
			if st.Startup {
				t.Fatalf("the pacer never left startup on a %v feed", tc.feed)
			}
			if q := l.meanQueue(); q > 100*time.Millisecond {
				t.Fatalf("a standing queue of %v on a %v feed: the rate stays above the link", q, tc.feed)
			}
			if st.Rate > 1.5*link || st.Rate < 0.3*link {
				t.Fatalf("rate %.0f KB/s is far from the %d KB/s link", st.Rate/1024, link>>10)
			}
		})
	}
}

// On a loaded machine each round trip sample runs a few milliseconds late,
// because the scheduler runs the endpoints late. On the TCP carrier a round
// holds one ping sample, so now and then two rounds in a row read over the
// queue target with no queue on the path. A cut from such rounds is noise.
// The pacer must climb back to the link after it: a knee set by noise must
// not hold the lane at a fraction of the link for the rest of the transfer.
func TestPacerNoisySamplesKeepTheLink(t *testing.T) {
	const link = 2.5e6
	l := newPacerLink(link, 50*time.Millisecond, 50*time.Millisecond)
	l.st.Every = 50 * time.Millisecond
	seed := uint32(1)
	l.noise = func(int) time.Duration {
		seed = seed*1664525 + 1013904223
		return time.Duration(seed>>8%9000) * time.Microsecond
	}
	l.run(10 * time.Second)
	l.sentSum, l.queueSum, l.queueTicks = 0, 0, 0
	const window = 30 * time.Second
	l.run(window)
	st := l.p.Stats()
	got := l.sentSum / window.Seconds()
	t.Logf("goodput %.0f KB/s, link %.0f KB/s, cuts %d, knee %.0f KB/s, peak %.0f KB/s, mean queue %v",
		got/1024, link/1024, st.Cuts, l.p.capEst/1024, l.p.peak/1024, l.meanQueue())
	if got < 0.7*link {
		t.Fatalf("the pacer held the lane at %.0f%% of the link on noisy samples", 100*got/link)
	}
	if q := l.meanQueue(); q > 25*time.Millisecond {
		t.Fatalf("a standing queue of %v", q)
	}
}

// A busy CPU in startup is not a queue on the path. In the busy span the
// sender runs one tick in four, its timers fire late, and it reads each ack
// late, so the samples of that span grow. It must not end slow
// start, or a transfer on a loaded machine climbs at PacerGrow from about
// half the peak.
func TestPacerStallKeepsStartup(t *testing.T) {
	l := newPacerLink(64<<20, 40*time.Millisecond, 2*time.Millisecond)
	l.slowAt, l.slowFor, l.slowAdd = 200*time.Millisecond, 150*time.Millisecond, 20*time.Millisecond
	l.run(200 * time.Millisecond)
	if !l.p.Stats().Startup {
		t.Fatal("the pacer left startup before the CPU got busy")
	}
	l.run(150 * time.Millisecond)
	st := l.p.Stats()
	t.Logf("after the busy span: rate %.0f KB/s, cuts %d, startup %v", st.Rate/1024, st.Cuts, st.Startup)
	if !st.Startup {
		t.Fatal("a busy CPU ended startup on a link with no queue")
	}
}

// A delay that the lane does not cause must not slow it down: a longer route,
// or a relay that holds packets for up to a few milliseconds and keeps them in
// order. A cut cannot clear such a delay, so a pacer that reads it as its own
// queue cuts to pacerMinRate and stays there. A link that got slower is the
// control: there the queue is real, and the pacer must keep it short.
func TestPacerKeepsTheLinkOnADelayItDidNotCause(t *testing.T) {
	const link = 5e6
	for _, tc := range []struct {
		name   string
		jitter int
		base   time.Duration
		rate   float64
	}{
		{"longer route", 100, 32 * time.Millisecond, link},
		{"jitter", 8000, 20 * time.Millisecond, link},
		{"slower link", 100, 20 * time.Millisecond, 0.4 * link},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for seed := range uint64(8) {
				rng := rand.New(rand.NewPCG(seed, 7))
				l := newPacerLink(link, 20*time.Millisecond, time.Millisecond)
				up, down := 0, 0
				l.noise = func(int) time.Duration {
					up = max(up-1000, rng.IntN(tc.jitter))
					down = max(down-1000, rng.IntN(tc.jitter))
					return time.Duration(up+down) * time.Microsecond
				}
				l.run(5 * time.Second)
				l.base, l.rate = tc.base, tc.rate
				l.run(5 * time.Second)
				l.sentSum, l.queueSum, l.queueTicks = 0, 0, 0
				const window = 60 * time.Second
				l.run(window)
				got := l.sentSum / window.Seconds()
				t.Logf("seed %d: %.0f%% of the link, slack %v, mean queue %v", seed, 100*got/tc.rate, l.p.Stats().Slack, l.meanQueue())
				if got < 0.8*tc.rate {
					t.Fatalf("seed %d: the pacer held the lane at %.0f%% of the link", seed, 100*got/tc.rate)
				}
				if q := l.meanQueue(); q > 10*time.Millisecond {
					t.Fatalf("seed %d: a standing queue of %v", seed, q)
				}
			}
		})
	}
}

// A lane that sits at the lowest rate must climb back without a new pacer.
func TestPacerLeavesTheFloor(t *testing.T) {
	const link = 5e6
	l := newPacerLink(link, 20*time.Millisecond, time.Millisecond)
	l.run(5 * time.Second)
	l.base = 32 * time.Millisecond
	l.p.rate, l.p.capEst, l.p.peak = pacerMinRate, pacerMinRate, pacerMinRate
	l.run(5 * time.Second)
	l.sentSum = 0
	l.run(5 * time.Second)
	if got := l.sentSum / 5; got < 0.8*link {
		t.Fatalf("five seconds after it sat at the lowest rate, the lane carries %.0f%% of the link", 100*got/link)
	}
}

// A lane that sends only small replies has no queue of its own. The queue it
// sees belongs to a copy the other way, so it must keep its rate for the copy
// that follows.
func TestPacerReplyLaneKeepsItsRate(t *testing.T) {
	l := newPacerLink(5e6, 20*time.Millisecond, time.Millisecond)
	l.run(5 * time.Second)
	before := l.p.Stats().Rate
	l.queue = 0.03 * l.rate
	for i := range 5000 {
		l.now = l.now.Add(time.Millisecond)
		l.st.Latest = 50*time.Millisecond + time.Duration(i%7)*10*time.Microsecond
		if i%20 != 0 {
			continue
		}
		l.p.begin()
		l.p.mu.Lock()
		l.p.sample(l.p.rtt())
		l.p.step(l.now)
		l.p.sent += 20
		l.p.mu.Unlock()
		l.p.end()
	}
	if after := l.p.Stats().Rate; after < before/2 {
		t.Fatalf("small replies cut the lane from %.0f to %.0f KB/s", before/1e3, after/1e3)
	}
}
