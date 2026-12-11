package transport

import (
	"context"
	"net"
	"sync"
	"time"
)

// Default limits on connections that have not proved a key. sshd has the
// same kind of limit in MaxStartups.
const (
	// DefaultMaxPending is the most connections a listener holds before
	// Admit, from all addresses.
	DefaultMaxPending = 64
	// DefaultMaxPendingPerHost is the most connections a listener holds
	// before Admit from one IP address, or from one /56 for IPv6.
	DefaultMaxPendingPerHost = 8
)

const newHostShare = 4

const knownShare = 4

const (
	knownFor     = 7 * 24 * time.Hour
	gateMaxKnown = 1024
)

const (
	failBurst    = 8
	failWindow   = time.Minute
	maxBackoff   = 30 * time.Second
	gateMaxHosts = 4096
)

// Admit tells the listener that c proved its key. The connection stops
// counting toward the limits of ListenOptions, and on the TCP carrier the
// peer may open more than one stream. A server calls it before it answers
// the proof, so a client that opens streams right after the answer finds the
// gate open. It does nothing on a client connection.
func Admit(c Conn) {
	if g, ok := c.(gated); ok {
		g.admit()
	}
}

// Fail tells the listener that c failed to prove a key or broke the setup
// rules. After a burst of failures from one address, the listener refuses
// new connections from it for a back-off that grows up to 30 seconds. It does
// nothing on a client connection.
func Fail(c Conn) {
	if g, ok := c.(gated); ok {
		g.fail()
	}
}

type gated interface {
	admit()
	fail()
}

type hostState struct {
	pending int
	fails   int
	last    time.Time
}

type gate struct {
	max, perHost int
	now          func() time.Time

	mu    sync.Mutex
	total int
	hosts map[string]*hostState
	known map[string]time.Time
}

func newGate(max, perHost int) *gate {
	if max <= 0 {
		max = DefaultMaxPending
	}
	if perHost <= 0 {
		perHost = DefaultMaxPendingPerHost
	}
	return &gate{max: max, perHost: perHost, now: time.Now, hosts: map[string]*hostState{}, known: map[string]time.Time{}}
}

func hostKey(a net.Addr) string {
	var ip net.IP
	switch a := a.(type) {
	case *net.TCPAddr:
		ip = a.IP
	case *net.UDPAddr:
		ip = a.IP
	default:
		return a.String()
	}
	if v4 := ip.To4(); v4 != nil {
		return v4.String()
	}
	return ip.Mask(net.CIDRMask(56, 128)).String()
}

func backoff(fails int) time.Duration {
	if fails < failBurst {
		return 0
	}
	shift := min(fails-failBurst, 5)
	return min(time.Second<<shift, maxBackoff)
}

func (g *gate) enter(a net.Addr) *ticket {
	key := hostKey(a)
	now := g.now()
	g.mu.Lock()
	defer g.mu.Unlock()
	h := g.hosts[key]
	if h != nil && h.fails > 0 && now.Sub(h.last) > failWindow {
		h.fails = 0
	}
	if h != nil && now.Sub(h.last) < backoff(h.fails) {
		return nil
	}
	if g.total >= g.max || h != nil && h.pending >= g.perHost {
		return nil
	}
	reserve := 0
	if seen, ok := g.known[key]; !ok || now.Sub(seen) > knownFor {
		reserve = g.max / knownShare
	}
	if g.total >= g.max-reserve {
		return nil
	}
	if h != nil && h.pending > 0 && g.total >= g.max-reserve-g.max/newHostShare {
		return nil
	}
	if h == nil {
		if len(g.hosts) >= gateMaxHosts {
			g.pruneLocked(now)
		}
		h = &hostState{}
		g.hosts[key] = h
	}
	h.pending++
	g.total++
	return &ticket{g: g, key: key}
}

func (g *gate) pruneLocked(now time.Time) {
	for k, h := range g.hosts {
		if h.pending == 0 && now.Sub(h.last) > failWindow {
			delete(g.hosts, k)
		}
	}
}

func (g *gate) busy() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.total >= g.max/2
}

func (g *gate) rememberLocked(key string) {
	now := g.now()
	if _, ok := g.known[key]; !ok && len(g.known) >= gateMaxKnown {
		oldest, at := "", now
		for k, seen := range g.known {
			if seen.Before(at) {
				oldest, at = k, seen
			}
		}
		delete(g.known, oldest)
	}
	g.known[key] = now
}

type ticket struct {
	g    *gate
	key  string
	once sync.Once
}

func (t *ticket) end(admitted bool) {
	if t == nil {
		return
	}
	t.once.Do(func() {
		g := t.g
		g.mu.Lock()
		defer g.mu.Unlock()
		g.total--
		h := g.hosts[t.key]
		if h == nil {
			return
		}
		h.pending--
		if admitted {
			h.fails = 0
			g.rememberLocked(t.key)
		}
		if h.pending == 0 && h.fails == 0 {
			delete(g.hosts, t.key)
		}
	})
}

func (t *ticket) fail() {
	if t == nil {
		return
	}
	g := t.g
	g.mu.Lock()
	h := g.hosts[t.key]
	if h == nil {
		if len(g.hosts) >= gateMaxHosts {
			g.pruneLocked(g.now())
		}
		h = &hostState{}
		g.hosts[t.key] = h
	}
	h.fails++
	h.last = g.now()
	g.mu.Unlock()
}

func (t *ticket) releaseOnClose(ctx context.Context) {
	if t == nil {
		return
	}
	context.AfterFunc(ctx, func() { t.end(false) })
}
