package transport

import (
	"net"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

const (
	silenceFirst = time.Second
	silenceEvery = 500 * time.Millisecond

	silenceSlowest = 4 << 10
)

type tcpLook struct {
	ok    bool
	heard bool
	acked uint64
	rtt   time.Duration
}

type countedConn struct {
	net.Conn
	got atomic.Uint64
	put atomic.Uint64
}

func (c *countedConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.got.Add(uint64(n))
	}
	return n, err
}

func (c *countedConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	if n > 0 {
		c.put.Add(uint64(n))
	}
	return n, err
}

type silenceProbe struct {
	m     *muxConn
	raw   *countedConn
	sys   syscall.RawConn
	quiet chan struct{}

	mu      sync.Mutex
	timer   *time.Timer
	armed   bool
	written uint64
	pinged  uint64
	covered uint64
	pingAt  uint64
	got     uint64
	mark    uint64
	at      time.Time
	gap     time.Duration
	silent  time.Duration
	told    time.Duration
}

func (m *muxConn) Silence() <-chan struct{} {
	if m.raw == nil {
		return nil
	}
	if p := m.probe.Load(); p != nil {
		return p.quiet
	}
	p := &silenceProbe{m: m, raw: m.raw, quiet: make(chan struct{}, 1)}
	if sc, ok := m.raw.Conn.(syscall.Conn); ok {
		p.sys, _ = sc.SyscallConn()
	}
	m.probe.CompareAndSwap(nil, p)
	return m.probe.Load().quiet
}

func (p *silenceProbe) wrote(n int) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.written += uint64(n)
	if p.armed {
		return
	}
	p.armed = true
	p.silent, p.told = 0, 0
	p.at = time.Now()
	p.look(0, 0)
	p.reset(silenceFirst)
}

func (p *silenceProbe) pinging() {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.pinged, p.pingAt = p.written, p.raw.put.Load()
	p.mu.Unlock()
}

func (p *silenceProbe) answered() (more bool) {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.covered = p.pinged
	if p.covered != p.written {
		return true
	}
	p.armed = false
	if p.timer != nil {
		p.timer.Stop()
	}
	return false
}

func (p *silenceProbe) reset(d time.Duration) {
	p.gap = d
	if p.timer == nil {
		p.timer = time.AfterFunc(d, p.check)
		return
	}
	p.timer.Reset(d)
}

func (p *silenceProbe) look(since, rtt time.Duration) (heard bool, limit time.Duration) {
	got := p.raw.got.Load()
	heard = got != p.got
	p.got = got
	l := tcpLook{}
	if p.sys != nil {
		put := p.raw.put.Load()
		_ = p.sys.Control(func(fd uintptr) { l = lookTCP(int(fd), &p.mark, put, since) })
	}
	if l.ok {
		rtt = l.rtt
	}
	d := max(SilentAfter, 2*rtt)
	onTheWay := l.ok && (p.pinged == p.covered || l.acked <= p.pingAt+1)
	if !onTheWay {
		d += time.Duration(p.written-p.covered) * time.Second / silenceSlowest
	}
	return heard || onTheWay && l.heard, d
}

func (p *silenceProbe) check() {
	select {
	case <-p.m.done:
		return
	default:
	}
	rtt := p.m.RTT()
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.armed {
		return
	}
	now := time.Now()
	since := now.Sub(p.at)
	p.at = now
	heard, limit := p.look(since, rtt)
	if heard {
		p.silent, p.told = 0, 0
	} else {
		p.silent += min(since, p.gap+silenceEvery)
	}
	if p.silent >= limit && (p.told == 0 || p.silent-p.told >= SilentAfter) {
		p.told = p.silent
		select {
		case p.quiet <- struct{}{}:
		default:
		}
	}
	p.reset(silenceEvery)
}

func (p *silenceProbe) stop() {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.armed = false
	if p.timer != nil {
		p.timer.Stop()
	}
	p.mu.Unlock()
}
