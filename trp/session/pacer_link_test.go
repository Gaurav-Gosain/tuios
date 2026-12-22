package session

import (
	"context"
	"math/rand/v2"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"tuios.dev/trp/transport"
)

const simPacket = 1200

type simLink struct {
	mu     sync.Mutex
	rate   float64
	base   time.Duration
	queue  time.Duration
	jitter time.Duration
	loss   float64
	rng    *rand.Rand
	free   time.Time
}

func newSimLink(mbit float64, base, queue time.Duration) *simLink {
	return &simLink{rate: mbit * 1e6 / 8, base: base, queue: queue, rng: rand.New(rand.NewPCG(1, 2)), free: time.Now()}
}

func (l *simLink) set(f func()) {
	l.mu.Lock()
	f()
	l.mu.Unlock()
}

func (l *simLink) wait(now time.Time) time.Duration { return max(l.free.Sub(now), 0) }

func (l *simLink) admit(at time.Time, n int) (time.Time, bool) {
	w := l.wait(at)
	if w > l.queue || l.loss > 0 && l.rng.Float64() < l.loss {
		return time.Time{}, false
	}
	l.free = at.Add(w + time.Duration(float64(n)/l.rate*float64(time.Second)))
	return l.free, true
}

type simAck struct {
	at, sent time.Time
	n        int
	lost     bool
}

type simConn struct {
	transport.Conn
	l    *simLink
	tcp  bool
	sock float64

	acks     []simAck
	lastAck  time.Time
	inflight int
	cwnd     float64
	ssthresh float64
	cutAt    time.Time
	st       transport.RTTStats
	pingAt   time.Time
	pong     time.Time
	got      int64
}

func newSimConn(l *simLink, tcp bool) *simConn {
	return &simConn{l: l, tcp: tcp, sock: 1 << 20, cwnd: 32 * simPacket, ssthresh: 1 << 40}
}

func (c *simConn) RTTStats() transport.RTTStats {
	c.l.mu.Lock()
	defer c.l.mu.Unlock()
	c.settle(time.Now())
	return c.st
}

func (c *simConn) settle(now time.Time) {
	for len(c.acks) > 0 && !c.acks[0].at.After(now) {
		a := c.acks[0]
		c.acks = c.acks[1:]
		c.inflight -= a.n
		if a.lost {
			c.st.Lost++
			if a.sent.After(c.cutAt) {
				c.cwnd = max(c.cwnd*0.7, 4*simPacket)
				c.ssthresh = c.cwnd
				c.cutAt = now
			}
			continue
		}
		c.got += int64(a.n)
		if c.tcp {
			continue
		}
		if c.cwnd < c.ssthresh {
			c.cwnd += float64(a.n)
		} else {
			c.cwnd += 3 * simPacket * float64(a.n) / c.cwnd
		}
		c.observe(a.at.Sub(a.sent))
	}
	if !c.tcp || c.pingAt.IsZero() {
		return
	}
	if !c.pong.After(now) {
		c.observe(c.pong.Sub(c.pingAt))
		c.pingAt = time.Time{}
		c.st.Waiting = 0
		return
	}
	c.st.Waiting = now.Sub(c.pingAt)
}

func (c *simConn) observe(d time.Duration) {
	d += time.Duration(c.l.rng.Int64N(50_000))
	c.st.Latest = d
	if c.st.Min == 0 || d < c.st.Min {
		c.st.Min = d
	}
	if c.st.Smoothed == 0 {
		c.st.Smoothed = d
	}
	c.st.Smoothed = (7*c.st.Smoothed + d) / 8
	if c.tcp {
		c.st.Every = c.st.Smoothed
	}
}

func (c *simConn) ackTime(depart time.Time) time.Time {
	at := depart.Add(c.l.base)
	if c.l.jitter > 0 {
		at = at.Add(time.Duration(c.l.rng.Int64N(int64(c.l.jitter))))
	}
	if at.Before(c.lastAck) {
		at = c.lastAck
	}
	c.lastAck = at
	return at
}

func (c *simConn) write(b int) {
	for b > 0 {
		c.l.mu.Lock()
		now := time.Now()
		c.settle(now)
		full := c.tcp && c.l.wait(now) > c.l.queue+time.Duration(c.sock/c.l.rate*float64(time.Second)) || !c.tcp && float64(c.inflight) >= c.cwnd
		if full {
			c.l.mu.Unlock()
			time.Sleep(time.Millisecond)
			continue
		}
		n := min(b, simPacket)
		b -= n
		c.st.Sent++
		var depart time.Time
		ok := true
		if c.tcp {
			depart = now.Add(c.l.wait(now) + time.Duration(float64(n)/c.l.rate*float64(time.Second)))
			c.l.free = depart
		} else {
			depart, ok = c.l.admit(now, n)
		}
		if !ok {
			depart = now.Add(c.l.wait(now))
		}
		at := c.ackTime(depart)
		c.acks = append(c.acks, simAck{at: at, sent: now, n: n, lost: !ok})
		c.inflight += n
		if c.tcp && c.pingAt.IsZero() {
			c.pingAt, c.pong = now, at
		}
		c.l.mu.Unlock()
	}
}

func (c *simConn) received() int64 {
	c.l.mu.Lock()
	defer c.l.mu.Unlock()
	c.settle(time.Now())
	return c.got
}

type simStream struct {
	transport.Stream
	c     *simConn
	stall chan struct{}
	n     int64
}

func (s *simStream) Write(b []byte) (int, error) {
	if s.stall != nil {
		<-s.stall
	}
	s.c.write(len(b))
	s.c.l.mu.Lock()
	s.n += int64(len(b))
	s.c.l.mu.Unlock()
	return len(b), nil
}

func (s *simStream) sent() int64 {
	s.c.l.mu.Lock()
	defer s.c.l.mu.Unlock()
	return s.n
}

func simCopy(ctx context.Context, s *simStream, p *Pacer, size int) {
	w := PaceStream(s, p)
	b := make([]byte, size)
	go func() {
		for ctx.Err() == nil {
			_, _ = w.Write(b)
		}
	}()
}

type simRun struct {
	share          float64
	wait50, wait95 time.Duration
}

func simMeasure(l *simLink, d time.Duration, conns ...*simConn) simRun {
	var from, to int64
	for _, c := range conns {
		from += c.received()
	}
	var keys []time.Duration
	for at := time.Now(); time.Since(at) < d; {
		time.Sleep(7 * time.Millisecond)
		l.set(func() { keys = append(keys, l.wait(time.Now())) })
	}
	for _, c := range conns {
		to += c.received()
	}
	slices.Sort(keys)
	return simRun{share: float64(to-from) / d.Seconds() / l.rate, wait50: keys[len(keys)/2], wait95: keys[len(keys)*95/100]}
}

func inBubble(t *testing.T, f func(t *testing.T, ctx context.Context)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		f(t, ctx)
		cancel()
		time.Sleep(3 * time.Minute)
	})
}
