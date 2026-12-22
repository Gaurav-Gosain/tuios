package session

import (
	"context"
	"testing"
	"time"

	"tuios.dev/trp/transport"
)

func TestPacerIdleRestart(t *testing.T) {
	inBubble(t, func(t *testing.T, ctx context.Context) {
		st := transport.RTTStats{Min: 25 * ms, Latest: 25 * ms}
		p := NewPacer(func() transport.RTTStats { return st })
		p.rate, p.knee, p.start = 5e6, 5e6, false
		p.peak, p.best = p.rate, p.rate
		time.Sleep(2 * time.Second)
		if err := p.Wait(ctx, pacerPacket); err != nil {
			t.Fatal(err)
		}
		if p.start || p.rate != 5e6 || p.knee != 5e6 {
			t.Fatal("a short pause lost the rate")
		}

		time.Sleep(2 * time.Minute)
		st.Min, st.Latest = 250*ms, 250*ms
		if err := p.Wait(ctx, pacerPacket); err != nil {
			t.Fatal(err)
		}
		if !p.start || p.rate != pacerStartRate || p.knee+p.peak+p.best != 0 || p.base != st.Latest || p.low != st.Min {
			t.Fatalf("the next copy kept the old path: %+v", p.Stats())
		}
	})
}

func TestPacerLossNeedsDelay(t *testing.T) {
	for _, delay := range []time.Duration{0, 4 * ms} {
		t.Run(delay.String(), func(t *testing.T) {
			inBubble(t, func(t *testing.T, _ context.Context) {
				p := NewPacer(nil)
				p.base, p.low, p.rate = 25*ms, 25*ms, 5e6
				// A saturated round loses 10% of its packets. Even with the
				// short queue the delay stays below the normal 5 ms target.
				p.round = round{at: time.Now(), sent: 125000, held: true, min: p.base + delay, samples: 10, pkts: 100}
				p.stats = transport.RTTStats{Sent: 200, Lost: 10}
				time.Sleep(25 * ms)
				p.step(time.Now())
				p.round.min, p.round.samples = p.base, 10
				time.Sleep(25 * ms)
				p.step(time.Now())
				if delay == 0 && (!p.start || p.cuts != 0 || p.knee != 0) {
					t.Errorf("loss without a queue cut the rate: %+v", p.Stats())
				}
				if delay > 0 && (p.cuts != 1 || p.rate >= 5e6) {
					t.Errorf("a short queue with drops did not cut the rate: %+v", p.Stats())
				}
			})
		})
	}
}

func TestPacerShortBufferDrops(t *testing.T) {
	inBubble(t, func(t *testing.T, ctx context.Context) {
		l := newSimLink(40, 25*ms, 4*ms)
		c := newSimConn(l, false)
		p := NewPacer(c.RTTStats)
		simCopy(ctx, &simStream{c: c}, p, 64<<10)
		time.Sleep(4 * time.Second)
		r := simMeasure(l, 10*time.Second, c)
		if c.RTTStats().Lost == 0 || p.Stats().Cuts == 0 || r.share < 0.8 {
			t.Errorf("4 ms buffer: %d drops, %d cuts, %.1f%% share", c.RTTStats().Lost, p.Stats().Cuts, 100*r.share)
		}
	})
}

func TestPacerSequentialFiles(t *testing.T) {
	inBubble(t, func(t *testing.T, _ context.Context) {
		l := newSimLink(20, 50*ms, 200*ms)
		c := newSimConn(l, false)
		p := NewPacer(c.RTTStats)
		payload := make([]byte, 16<<10)
		start := time.Now()
		for range 60 {
			s := PaceStream(&simStream{c: c}, p)
			if _, err := s.Write(payload[:16]); err != nil {
				t.Fatal(err)
			}
			time.Sleep(l.base + l.wait(time.Now())) // Wait for the peer to accept the offer.
			if _, err := s.Write(payload); err != nil {
				t.Fatal(err)
			}
			time.Sleep(l.base + l.wait(time.Now()))
		}
		// Allow one round trip of pacing over all the files.
		wire := 60 * (2*l.base + time.Duration(float64(len(payload))/l.rate*float64(time.Second)))
		if elapsed := time.Since(start); elapsed > wire+l.base {
			t.Errorf("60 files took %v, want at most %v", elapsed, wire+l.base)
		}
	})
}

func TestPacerFasterLongPath(t *testing.T) {
	inBubble(t, func(t *testing.T, ctx context.Context) {
		l := newSimLink(4, 250*ms, 200*ms)
		c := newSimConn(l, false)
		simCopy(ctx, &simStream{c: c}, NewPacer(c.RTTStats), 64<<10)
		time.Sleep(10 * time.Second)
		l.set(func() { l.rate *= 10 })
		time.Sleep(5 * time.Second)
		r := simMeasure(l, 10*time.Second, c)
		if r.share < 0.30 || r.wait95 > 10*ms {
			t.Errorf("after the speed increase the copy carries %.1f%% with a wait of %v", 100*r.share, r.wait95)
		}
	})
}

func TestPacerRechecksRaisedBase(t *testing.T) {
	inBubble(t, func(t *testing.T, _ context.Context) {
		p := NewPacer(nil)
		p.low, p.base = 25*ms, 175*ms
		p.raised = time.Now()
		for range 2 {
			time.Sleep(pacerCheck)
			p.last = time.Now()
			p.round = round{at: p.last.Add(-p.base), min: p.base, sent: p.rate * p.base.Seconds(), samples: 3}
			time.Sleep(ms)
			p.step(time.Now())
			if !p.drain.on {
				t.Fatal("the pacer stopped checking a raised base")
			}
			time.Sleep(p.base)
			p.round.min, p.round.samples = p.base, 3
			p.step(time.Now())
			if p.drain.on {
				t.Fatal("the check did not finish at the raised base")
			}
		}
	})
}

type slowReaderStream struct{ *simStream }

func (s slowReaderStream) Write(b []byte) (int, error) {
	time.Sleep(40 * ms)
	return s.simStream.Write(b)
}

func TestPacerSlowReaderWithReverseQueue(t *testing.T) {
	inBubble(t, func(t *testing.T, _ context.Context) {
		l := newSimLink(40, 25*ms, 200*ms)
		c := newSimConn(l, false)
		p := NewPacer(c.RTTStats)
		p.base, p.low, p.rate = l.base, l.base, l.rate
		l.base += 40 * ms
		s := PaceStream(slowReaderStream{&simStream{c: c}}, p)
		for range 100 {
			if _, err := s.Write(make([]byte, 1024)); err != nil {
				t.Fatal(err)
			}
		}
		if st := p.Stats(); st.Slack > ms || st.Cuts != 0 {
			t.Errorf("the slow reader changed the path estimates: %+v", st)
		}
	})
}
