package transport

import (
	"context"
	"errors"
	"net"
	"slices"
	"sync"
	"time"
)

// Default limits on connections that have not proved a key. sshd has the
// same kind of limit in MaxStartups.
const (
	// DefaultMaxPending is the most first-time connections a listener holds
	// before Admit, from all addresses. One costs up to 100 KB.
	DefaultMaxPending = 1024
	// DefaultMaxPendingPerHost is the most connections a listener holds
	// before Admit from one IP address, or from one /56 for IPv6.
	DefaultMaxPendingPerHost = 8
)

const (
	knownRoom  = 64
	knownPerID = 2
	keepPlace  = 4 * time.Second
)

const (
	failBurst    = 8
	failWindow   = time.Minute
	maxBackoff   = 30 * time.Second
	gateMaxHosts = 4096
	provePause   = time.Second
)

// CodeBusy is the close code of a connection that lost its place among the
// connections that have not proved a key. The client may dial again.
const CodeBusy = 0x7102

const busyReason = "the server is busy"

var errBusy = errors.New("trp: " + busyReason)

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

// Recognize tells the listener that c showed a pass that only a client that
// signed in before can hold, such as a resume token. id names the holder. The
// connection then waits among the known clients, where a flood of new
// connections does not reach it. It still has to prove its key. It does
// nothing on a client connection.
func Recognize(c Conn, id string) {
	if g, ok := c.(gated); ok {
		g.place().recognize(id)
	}
}

// Restricted reports whether the address of c is in the back-off of Fail and c
// has not been recognized. The server must close such a connection and not let
// it try a key.
func Restricted(c Conn) bool {
	g, ok := c.(gated)
	return ok && g.place().isRestricted()
}

type gated interface {
	admit()
	fail()
	place() *ticket
}

type failState struct {
	fails       int
	last, tried time.Time
}

type crowd struct{ n int }

type gate struct {
	max, perHost int
	now          func() time.Time
	store        *knownStore

	mu       sync.Mutex
	waiting  []*ticket
	known    []*ticket
	networks map[string]*crowd
	hosts    map[string]*crowd
	fails    map[string]*failState
}

func newGate(room, perHost int, store *knownStore) *gate {
	if room <= 0 {
		room = DefaultMaxPending
	}
	if perHost <= 0 {
		perHost = DefaultMaxPendingPerHost
	}
	if store == nil {
		store = newKnownStore("")
	}
	return &gate{
		max: room, perHost: perHost, now: time.Now, store: store,
		networks: map[string]*crowd{}, hosts: map[string]*crowd{}, fails: map[string]*failState{},
	}
}

func hostKey(a net.Addr) string {
	ip := addrIP(a)
	if ip == nil {
		return a.String()
	}
	if v4 := ip.To4(); v4 != nil {
		return v4.String()
	}
	return ip.Mask(net.CIDRMask(56, 128)).String()
}

func networkKey(a net.Addr) string {
	ip := addrIP(a)
	if v4 := ip.To4(); v4 != nil {
		return v4.Mask(net.CIDRMask(16, 32)).String()
	}
	return ip.Mask(net.CIDRMask(32, 128)).String()
}

func addrIP(a net.Addr) net.IP {
	switch a := a.(type) {
	case *net.TCPAddr:
		return a.IP
	case *net.UDPAddr:
		return a.IP
	}
	return nil
}

func backoff(fails int) time.Duration {
	if fails < failBurst {
		return 0
	}
	shift := min(fails-failBurst, 5)
	return min(time.Second<<shift, maxBackoff)
}

func (g *gate) enter(a net.Addr, tcp bool) *ticket {
	t := &ticket{g: g, host: hostKey(a), network: networkKey(a), tcp: tcp, at: g.now()}
	now := t.at
	g.mu.Lock()
	defer g.mu.Unlock()
	if f := g.fails[t.host]; f != nil && now.Sub(f.last) < backoff(f.fails) {
		if now.Sub(f.tried) < provePause {
			return nil
		}
		f.tried = now
		t.restricted = true
	}
	mine := func(o *ticket) bool { return o.host == t.host }
	if g.store.has(t.host, now) && (len(g.known) < knownRoom || slices.ContainsFunc(g.known, mine)) {
		if g.count(g.known, mine) >= g.perHost {
			g.evictLocked(g.known, mine)
		}
		if len(g.known) < knownRoom {
			t.known = true
			g.known = append(g.known, t)
			return t
		}
	}
	t.netCrowd, t.hostCrowd = joinCrowd(g.networks, t.network), joinCrowd(g.hosts, t.host)
	if (t.hostCrowd.n >= g.perHost || len(g.waiting) >= g.max) && !g.takePlaceLocked(t, now) {
		return nil
	}
	g.waiting = append(g.waiting, t)
	g.networks[t.network], g.hosts[t.host] = t.netCrowd, t.hostCrowd
	t.netCrowd.n++
	t.hostCrowd.n++
	return t
}

func (g *gate) count(room []*ticket, is func(*ticket) bool) int {
	n := 0
	for _, t := range room {
		if is(t) {
			n++
		}
	}
	return n
}

func (g *gate) takePlaceLocked(t *ticket, now time.Time) bool {
	first, last, free := g.payersLocked(t)
	switch {
	case first == nil:
		return false
	case now.Sub(first.at) >= keepPlace:
		last = first
	case !free:
		return false
	}
	g.evictLocked(g.waiting, func(o *ticket) bool { return o == last })
	return true
}

func (g *gate) payersLocked(t *ticket) (first, last *ticket, free bool) {
	if t.hostCrowd.n >= g.perHost {
		first, last = g.endsLocked(func(o *ticket) bool { return o.hostCrowd == t.hostCrowd })
		return first, last, false
	}
	most := 0
	for _, o := range g.waiting {
		most = max(most, o.netCrowd.n)
	}
	from := func(o *ticket) bool { return o.netCrowd.n == most }
	free = t.netCrowd.n+1 < most
	near := !free && t.netCrowd.n > 0
	if near {
		from = func(o *ticket) bool { return o.netCrowd == t.netCrowd }
	}
	largest := 0
	for _, o := range g.waiting {
		if from(o) {
			largest = max(largest, o.hostCrowd.n)
		}
	}
	first, last = g.endsLocked(func(o *ticket) bool { return from(o) && o.hostCrowd.n == largest })
	return first, last, free || near && t.hostCrowd.n+1 < largest
}

func (g *gate) endsLocked(is func(*ticket) bool) (first, last *ticket) {
	for _, t := range g.waiting {
		if is(t) {
			if first == nil {
				first = t
			}
			last = t
		}
	}
	return first, last
}

func joinCrowd(m map[string]*crowd, key string) *crowd {
	c := m[key]
	if c == nil {
		c = &crowd{}
	}
	return c
}

func (g *gate) evictLocked(room []*ticket, is func(*ticket) bool) {
	i := slices.IndexFunc(room, is)
	if i < 0 {
		return
	}
	t := room[i]
	g.removeLocked(t)
	t.evicted = true
	if t.shut != nil {
		go t.shut()
	}
}

func (g *gate) removeLocked(t *ticket) {
	if t.gone {
		return
	}
	t.gone = true
	if t.known {
		g.known = slices.DeleteFunc(g.known, func(o *ticket) bool { return o == t })
		return
	}
	g.leaveLocked(t)
}

func (g *gate) leaveLocked(t *ticket) {
	g.waiting = slices.DeleteFunc(g.waiting, func(o *ticket) bool { return o == t })
	if t.netCrowd.n--; t.netCrowd.n <= 0 {
		delete(g.networks, t.network)
	}
	if t.hostCrowd.n--; t.hostCrowd.n <= 0 {
		delete(g.hosts, t.host)
	}
}

func (g *gate) busy() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.waiting) >= max(g.max/4, 1)
}

func (g *gate) failLocked(host string) {
	now := g.now()
	f := g.fails[host]
	if f == nil {
		if len(g.fails) >= gateMaxHosts && !g.dropFailLocked(now) {
			return
		}
		f = &failState{}
		g.fails[host] = f
	}
	if now.Sub(f.last) > failWindow {
		f.fails = 0
	}
	f.fails++
	f.last = now
}

func (g *gate) dropFailLocked(now time.Time) bool {
	oldest := ""
	for host, f := range g.fails {
		if now.Sub(f.last) >= backoff(f.fails) && (oldest == "" || f.last.Before(g.fails[oldest].last)) {
			oldest = host
		}
	}
	delete(g.fails, oldest)
	return oldest != ""
}

type ticket struct {
	g             *gate
	host, network string
	tcp           bool
	at            time.Time
	netCrowd      *crowd
	hostCrowd     *crowd

	id         string
	shut       func()
	known      bool
	restricted bool
	evicted    bool
	gone       bool
}

type ticketKey struct{}

func ticketOf(ctx context.Context) *ticket {
	t, _ := ctx.Value(ticketKey{}).(*ticket)
	return t
}

func (t *ticket) onEvict(shut func()) bool {
	if t == nil {
		return true
	}
	t.g.mu.Lock()
	defer t.g.mu.Unlock()
	t.shut = shut
	return !t.evicted
}

func (t *ticket) recognize(id string) {
	if t == nil {
		return
	}
	g := t.g
	g.mu.Lock()
	defer g.mu.Unlock()
	t.restricted = false
	if t.gone || t.known || len(g.known) >= knownRoom || g.count(g.known, func(o *ticket) bool { return o.id == id }) >= knownPerID {
		return
	}
	g.leaveLocked(t)
	t.known, t.id = true, id
	g.known = append(g.known, t)
}

func (t *ticket) isRestricted() bool {
	if t == nil {
		return false
	}
	t.g.mu.Lock()
	defer t.g.mu.Unlock()
	return t.restricted
}

func (t *ticket) end(admitted bool) {
	if t == nil {
		return
	}
	g := t.g
	g.mu.Lock()
	defer g.mu.Unlock()
	if t.gone {
		return
	}
	g.removeLocked(t)
	if admitted {
		delete(g.fails, t.host)
		g.store.add(t.host, g.now())
	}
}

func (t *ticket) fail() {
	if t == nil {
		return
	}
	t.g.mu.Lock()
	defer t.g.mu.Unlock()
	t.g.failLocked(t.host)
}

func (t *ticket) releaseOnClose(ctx context.Context) {
	if t == nil {
		return
	}
	context.AfterFunc(ctx, func() { t.end(false) })
}
