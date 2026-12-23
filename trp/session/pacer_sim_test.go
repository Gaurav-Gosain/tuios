package session

import (
	"context"
	"math"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"tuios.dev/trp/transport"
)

const ms = time.Millisecond

type linkCase struct {
	name   string
	mbit   float64
	base   time.Duration
	queue  time.Duration
	jitter time.Duration
	quic   bool
	tcp    bool
	lanes  int
	change func(l *simLink)
	share  float64
	wait   time.Duration
}

func longer(d time.Duration) func(l *simLink) {
	return func(l *simLink) { l.set(func() { l.base += d }) }
}

func times(f float64) func(l *simLink) {
	return func(l *simLink) { l.set(func() { l.rate *= f }) }
}

func flip(d, every time.Duration) func(l *simLink) {
	return func(l *simLink) {
		go func() {
			for i := range 20 {
				l.set(func() { l.base += d * time.Duration(1-2*(i%2)) })
				time.Sleep(every)
			}
		}()
	}
}

// A copy must carry most of the link and keep a keystroke fast on every path:
// a slow link with a deep buffer, a relay with jitter, a route that gets
// longer or flips, a link that gets slower. Wait is the most a keystroke may
// wait at p95 above the round trip of the path. The change happens after ten
// seconds, and the measurement starts ten seconds later.
//
// The link is one bottleneck in virtual time: a rate, a drop-tail queue, a
// delay, and a jitter that keeps packets in order. The real Wait runs on it
// with its timers and goroutines. The QUIC carrier has a congestion window
// that halves on loss, and a sample per ack. The TCP one never loses, holds a
// megabyte in front of the queue, and has one ping out at a time.
//
// Each case fails with a pacer that takes any delay above the lifetime
// minimum for its own queue, or that keeps a learned delay for a while, or
// that needs a sample in each round to cut.
func TestPacerHoldsEachLink(t *testing.T) {
	for _, c := range []linkCase{
		{name: "0.5M buffer 1s", mbit: 0.5, base: 25 * ms, queue: time.Second, quic: true, tcp: true, share: 0.7, wait: 100 * ms},
		{name: "1M buffer 50ms", mbit: 1, base: 25 * ms, queue: 50 * ms, quic: true, tcp: true, share: 0.65, wait: 75 * ms},
		{name: "1M buffer 200ms", mbit: 1, base: 25 * ms, queue: 200 * ms, quic: true, tcp: true, share: 0.65, wait: 75 * ms},
		{name: "1M buffer 1s", mbit: 1, base: 25 * ms, queue: time.Second, quic: true, tcp: true, share: 0.65, wait: 75 * ms},
		{name: "5M buffer 50ms", mbit: 5, base: 25 * ms, queue: 50 * ms, quic: true, tcp: true, share: 0.85, wait: 20 * ms},
		{name: "5M buffer 200ms", mbit: 5, base: 25 * ms, queue: 200 * ms, quic: true, tcp: true, share: 0.85, wait: 20 * ms},
		{name: "5M buffer 1s", mbit: 5, base: 25 * ms, queue: time.Second, quic: true, tcp: true, share: 0.85, wait: 20 * ms},
		{name: "40M", mbit: 40, base: 25 * ms, queue: 200 * ms, quic: true, tcp: true, share: 0.85, wait: 12 * ms},
		{name: "400M", mbit: 400, base: 25 * ms, queue: 50 * ms, quic: true, tcp: true, share: 0.85, wait: 15 * ms},
		{name: "40M far", mbit: 40, base: 200 * ms, queue: 100 * ms, quic: true, tcp: true, share: 0.8, wait: 40 * ms},
		{name: "relay jitter 8ms", mbit: 40, base: 20 * ms, queue: 30 * ms, jitter: 8 * ms, quic: true, tcp: true, share: 0.8, wait: 20 * ms},
		{name: "relay jitter 16ms", mbit: 40, base: 20 * ms, queue: 30 * ms, jitter: 16 * ms, quic: true, tcp: true, share: 0.7, wait: 20 * ms},
		{name: "four lanes 40M", mbit: 40, base: 25 * ms, queue: 100 * ms, quic: true, tcp: true, lanes: 4, share: 0.7, wait: 30 * ms},
		{name: "two lanes 1M buffer 1s", mbit: 1, base: 25 * ms, queue: time.Second, quic: true, tcp: true, lanes: 2, share: 0.75, wait: 100 * ms},
		{name: "route 15ms longer", mbit: 40, base: 20 * ms, queue: 50 * ms, quic: true, tcp: true, change: longer(15 * ms), share: 0.8, wait: 15 * ms},
		{name: "route 100ms longer", mbit: 40, base: 20 * ms, queue: 50 * ms, quic: true, tcp: true, change: longer(100 * ms), share: 0.8, wait: 35 * ms},
		{name: "route 200ms longer", mbit: 40, base: 20 * ms, queue: 50 * ms, quic: true, tcp: true, change: longer(200 * ms), share: 0.8, wait: 35 * ms},
		{name: "route flips 50ms", mbit: 40, base: 20 * ms, queue: 200 * ms, quic: true, tcp: true, change: flip(50*ms, 3*time.Second), share: 0.7, wait: 25 * ms},
		{name: "route flips 150ms", mbit: 40, base: 20 * ms, queue: 200 * ms, quic: true, tcp: true, change: flip(150*ms, 5*time.Second), share: 0.7, wait: 35 * ms},
		{name: "ten times slower", mbit: 40, base: 20 * ms, queue: 200 * ms, quic: true, tcp: true, change: times(0.1), share: 0.8, wait: 20 * ms},
		{name: "ten times faster", mbit: 4, base: 20 * ms, queue: 200 * ms, quic: true, tcp: true, change: times(10), share: 0.8, wait: 20 * ms},
	} {
		for _, tcp := range []bool{false, true} {
			if tcp && !c.tcp || !tcp && !c.quic {
				continue
			}
			t.Run(map[bool]string{false: "quic ", true: "tcp "}[tcp]+c.name, func(t *testing.T) {
				inBubble(t, func(t *testing.T, ctx context.Context) {
					l := newSimLink(c.mbit, c.base, c.queue)
					l.jitter = c.jitter
					var conns []*simConn
					for range max(c.lanes, 1) {
						cn := newSimConn(l, tcp)
						simCopy(ctx, &simStream{c: cn}, NewPacer(cn.RTTStats), 64<<10)
						conns = append(conns, cn)
						time.Sleep(300 * ms)
					}
					time.Sleep(10 * time.Second)
					if c.change != nil {
						c.change(l)
					}
					time.Sleep(10 * time.Second)
					r := simMeasure(l, 24*time.Second, conns...)
					t.Logf("%.0f%% of the link, a keystroke waits p50 %v p95 %v", 100*r.share, r.wait50, r.wait95)
					if r.share < c.share {
						t.Errorf("the copy carries %.0f%% of the link, want %.0f%%", 100*r.share, 100*c.share)
					}
					if r.wait95 > c.wait {
						t.Errorf("a keystroke waits %v at p95, want at most %v", r.wait95, c.wait)
					}
				})
			})
		}
	}
}

// A copy next to an unpaced flow that holds the queue cannot make a keystroke
// fast. It must not stop, and once the other flow ends it must have the link
// with a short queue again: the delay of that queue must not stay as the
// delay of the path.
func TestPacerForgetsTheQueueOfAnotherFlow(t *testing.T) {
	for _, queue := range []time.Duration{50 * ms, 200 * ms, time.Second} {
		t.Run(queue.String(), func(t *testing.T) {
			inBubble(t, func(t *testing.T, ctx context.Context) {
				l := newSimLink(5, 25*ms, queue)
				c, rival := newSimConn(l, false), newSimConn(l, false)
				simCopy(ctx, &simStream{c: c}, NewPacer(c.RTTStats), 64<<10)
				time.Sleep(5 * time.Second)
				rctx, stop := context.WithCancel(ctx)
				simCopy(rctx, &simStream{c: rival}, nil, 64<<10)
				time.Sleep(5 * time.Second)
				with := simMeasure(l, 20*time.Second, c)
				stop()
				time.Sleep(3 * time.Second)
				alone := simMeasure(l, 10*time.Second, c)
				t.Logf("beside the flow %.0f%%, after it %.0f%% and a wait of %v at p95", 100*with.share, 100*alone.share, alone.wait95)
				if with.share < 0.05 {
					t.Errorf("the copy carries %.0f%% of the link beside another flow", 100*with.share)
				}
				if alone.share < 0.7 || alone.wait95 > 25*ms {
					t.Errorf("after the other flow the copy carries %.0f%% and a keystroke waits %v", 100*alone.share, alone.wait95)
				}
			})
		})
	}
}

// Noise lets a copy keep a longer queue. When the jitter ends, the queue must
// get short again.
func TestPacerForgetsTheJitter(t *testing.T) {
	inBubble(t, func(t *testing.T, ctx context.Context) {
		l := newSimLink(40, 20*ms, 200*ms)
		l.jitter = 16 * ms
		c := newSimConn(l, false)
		simCopy(ctx, &simStream{c: c}, NewPacer(c.RTTStats), 64<<10)
		time.Sleep(20 * time.Second)
		l.set(func() { l.jitter = 0 })
		time.Sleep(20 * time.Second)
		r := simMeasure(l, 20*time.Second, c)
		t.Logf("%.0f%% of the link, a wait of %v at p95", 100*r.share, r.wait95)
		if r.share < 0.8 || r.wait95 > 12*ms {
			t.Errorf("after the jitter the copy carries %.0f%% and a keystroke waits %v", 100*r.share, r.wait95)
		}
	})
}

// Every stream of a connection gets the same share, also a stream of small
// writes beside large ones. With one token bucket that all of them poll, the
// small writes took every token.
func TestPacerSharesTheRateBetweenStreams(t *testing.T) {
	for _, sizes := range [][]int{{512, 64 << 10}, {512, 16 << 10, 1 << 20}, make([]int, 20)} {
		inBubble(t, func(t *testing.T, ctx context.Context) {
			l := newSimLink(20, 25*ms, 50*ms)
			c := newSimConn(l, false)
			p := NewPacer(c.RTTStats)
			var streams []*simStream
			for _, size := range sizes {
				s := &simStream{c: c}
				streams = append(streams, s)
				simCopy(ctx, s, p, max(size, 1200))
			}
			time.Sleep(10 * time.Second)
			low, high, sum := int64(math.MaxInt64), int64(0), int64(0)
			for _, s := range streams {
				n := s.sent()
				low, high, sum = min(low, n), max(high, n), sum+n
			}
			t.Logf("%d streams sent %d to %d KB", len(sizes), low>>10, high>>10)
			if low*10 < high*8 {
				t.Errorf("of %d streams one sent %d KB and another %d KB", len(sizes), low>>10, high>>10)
			}
			if float64(sum) < 0.7*10*l.rate {
				t.Errorf("%d streams sent %d KB in 10 seconds", len(sizes), sum>>10)
			}
		})
	}
}

// A stream whose reader stopped blocks in the carrier. The others must go on,
// and the small replies beside it must not cut the rate because of the queue
// of a copy the other way.
func TestPacerStalledReaderHoldsNothing(t *testing.T) {
	inBubble(t, func(t *testing.T, ctx context.Context) {
		l := newSimLink(40, 25*ms, 200*ms)
		c := newSimConn(l, false)
		p := NewPacer(c.RTTStats)
		stuck := &simStream{c: c, stall: make(chan struct{})}
		simCopy(ctx, stuck, p, 64<<10)
		copyCtx, stop := context.WithCancel(ctx)
		simCopy(copyCtx, &simStream{c: c}, p, 64<<10)
		time.Sleep(5 * time.Second)
		if r := simMeasure(l, 5*time.Second, c); r.share < 0.8 {
			t.Errorf("beside a stalled reader the copy carries %.0f%% of the link", 100*r.share)
		}
		stop()
		time.Sleep(time.Second)
		before := p.Stats().Rate
		replies := PaceStream(&simStream{c: c}, p)
		for i := range 400 {
			if i%8 == 0 {
				l.set(func() { l.base += time.Duration(1-2*(i/8%2)) * 60 * ms })
			}
			_, _ = replies.Write(make([]byte, 20))
			time.Sleep(20 * ms)
		}
		if after := p.Stats().Rate; after < before/2 {
			t.Errorf("small replies cut the rate from %.0f to %.0f KB/s", before/1e3, after/1e3)
		}
		close(stuck.stall)
	})
}

// A suspended laptop and a clock that jumps must cost a moment, not the copy.
// The pacer must still see that the link got slower.
func TestPacerSurvivesClockJumps(t *testing.T) {
	for _, jump := range []time.Duration{-10 * time.Second, 10 * time.Second, time.Hour} {
		t.Run(jump.String(), func(t *testing.T) {
			inBubble(t, func(t *testing.T, ctx context.Context) {
				l := newSimLink(40, 25*ms, 200*ms)
				c := newSimConn(l, false)
				p := NewPacer(c.RTTStats)
				var ahead atomic.Int64
				p.now = func() time.Time { return time.Now().Add(time.Duration(ahead.Load())) }
				simCopy(ctx, &simStream{c: c}, p, 64<<10)
				time.Sleep(5 * time.Second)
				for range 4 {
					ahead.Add(int64(jump))
					time.Sleep(130 * ms)
				}
				l.set(func() { l.rate /= 4 })
				time.Sleep(2 * time.Second)
				r := simMeasure(l, 5*time.Second, c)
				t.Logf("%.0f%% of the link, a wait of %v at p95", 100*r.share, r.wait95)
				if r.share < 0.7 || r.wait95 > 25*ms {
					t.Errorf("after the jumps the copy carries %.0f%% and a keystroke waits %v", 100*r.share, r.wait95)
				}
			})
		})
	}
}

// A busy CPU in startup is not a queue on the path. Its timers fire late and
// it reads the acks late. That must not end slow start.
func TestPacerStallKeepsStartup(t *testing.T) {
	inBubble(t, func(t *testing.T, ctx context.Context) {
		l := newSimLink(4000, 40*ms, 200*ms)
		c := newSimConn(l, false)
		p := NewPacer(c.RTTStats)
		simCopy(ctx, &simStream{c: c}, p, 64<<10)
		time.Sleep(150 * ms)
		for range 3 {
			l.set(func() { l.base += 20 * ms })
			for range 80 {
				p.mu.Lock()
				p.round.late = 20 * ms
				p.mu.Unlock()
				time.Sleep(ms)
			}
			l.set(func() { l.base -= 20 * ms })
			for range 80 {
				p.mu.Lock()
				p.round.late = 20 * ms
				p.mu.Unlock()
				time.Sleep(ms)
			}
		}
		if !p.Stats().Startup {
			t.Error("a busy CPU ended startup on a link with no queue")
		}
	})
}

// A busy CPU also shows as a small delay while the copy cannot use its rate. The
// speed of that moment is not the speed of the link, so it must not end slow
// start or hold the rate down.
func TestPacerSlowWriterKeepsStartup(t *testing.T) {
	inBubble(t, func(t *testing.T, ctx context.Context) {
		l := newSimLink(4000, ms, 200*ms)
		c := newSimConn(l, false)
		p := NewPacer(c.RTTStats)
		s := PaceStream(&simStream{c: c}, p)
		for i := range 400 {
			if i == 200 {
				l.set(func() { l.base += 7 * ms })
			}
			if i == 240 {
				l.set(func() { l.base -= 7 * ms })
			}
			_, _ = s.Write(make([]byte, 100<<10))
			time.Sleep(2 * ms)
		}
		if st := p.Stats(); !st.Startup {
			t.Errorf("a slow writer ended startup at %.0f MB/s, cuts %d", st.Rate/1e6, st.Cuts)
		}
	})
}

// The TCP carrier has one ping out at a time, and a busy CPU answers it late.
// That says little about the link when the round had good samples before it. It
// must not cut the rate, and a drain that waits for the next ping must not take
// the slow moment for the speed of the link.
func TestPacerLatePing(t *testing.T) {
	for _, c := range []struct {
		name string
		rtt  func(at time.Duration) transport.RTTStats
		late bool
		cuts int
	}{
		{name: "after good samples", rtt: func(at time.Duration) transport.RTTStats {
			st := transport.RTTStats{Min: ms / 10, Latest: ms/10 + at/ms%7, Every: ms}
			if in := at % (30 * ms); in > 20*ms {
				st.Latest, st.Waiting = ms/10, in-20*ms
			}
			return st
		}},
		{name: "in a drain", late: true, cuts: 1, rtt: func(at time.Duration) transport.RTTStats {
			st := transport.RTTStats{Min: ms / 10, Latest: ms/10 + at/ms%7, Every: ms}
			switch {
			case at > 5*ms && at < 65*ms:
				st.Latest = 7*ms + at/ms%7
			case at >= 65*ms && at < 500*ms:
				st.Latest = 7 * ms
			}
			return st
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			inBubble(t, func(t *testing.T, ctx context.Context) {
				start := time.Now()
				p := NewPacer(func() transport.RTTStats { return c.rtt(time.Since(start)) })
				p.rate = 200e6
				low := p.rate
				for i := 0; time.Since(start) < 900*ms; i++ {
					if err := p.Wait(ctx, 16<<10); err != nil {
						t.Fatal(err)
					}
					low = min(low, p.Stats().Rate)
					if at := time.Since(start); c.late && at > 5*ms && i%4 == 0 {
						p.mu.Lock()
						p.round.late = 6 * ms
						p.mu.Unlock()
						time.Sleep(ms)
					}
				}
				if cuts := p.Stats().Cuts; low < 80e6 || cuts > c.cuts {
					t.Errorf("a late ping took the rate from 200 to %.0f MB/s with %d cuts", low/1e6, cuts)
				}
			})
		})
	}
}

type addrConn struct {
	transport.Conn
	ctx  context.Context
	addr string
	rtt  time.Duration
}

func (c *addrConn) RemoteAddr() net.Addr {
	a, _ := net.ResolveUDPAddr("udp", c.addr)
	return a
}
func (c *addrConn) RTTStats() transport.RTTStats {
	return transport.RTTStats{Min: c.rtt, Smoothed: c.rtt, Latest: c.rtt}
}
func (c *addrConn) Context() context.Context { return c.ctx }

// Two clients behind one address have a path each, so they share nothing. The
// streams of one connection share all. The state goes with the connection.
func TestPacerForIsPerConnection(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	near := &addrConn{ctx: ctx, addr: "203.0.113.10:50001", rtt: 5 * ms}
	far := &addrConn{ctx: ctx, addr: "203.0.113.10:50002", rtt: 80 * ms}
	for _, c := range []*addrConn{near, far} {
		if err := PacerFor(c).Wait(ctx, 100); err != nil {
			t.Fatal(err)
		}
	}
	if one, two := PacerFor(near), PacerFor(near); one.pace != two.pace {
		t.Error("two streams of one connection do not share a rate")
	}
	for _, c := range []*addrConn{near, far} {
		if st, ok := PacerStatsFor(c); !ok || st.MinRTT != c.rtt {
			t.Errorf("the client at %s has a lowest round trip of %v, want %v", c.addr, st.MinRTT, c.rtt)
		}
	}
	cancel()
	deadline := time.Now().Add(10 * time.Second)
	for {
		paces.Lock()
		_, a := paces.m[near]
		_, b := paces.m[far]
		paces.Unlock()
		if !a && !b {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("a closed connection left its state behind")
		}
		time.Sleep(ms)
	}
}
