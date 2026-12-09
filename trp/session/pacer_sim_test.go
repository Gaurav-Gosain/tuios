package session

import (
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
