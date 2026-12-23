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
	knownRoom    = 64
	knownPerID   = 2
	roomSeconds  = 4
	minTurns     = 64
	networkTurns = 4
	hostTurns    = 16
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

type gate struct {
	max, perHost, rate int
	now                func() time.Time
	store              *knownStore

	mu       sync.Mutex
	waiting  []*ticket
	known    []*ticket
	networks map[string]int
	fails    map[string]*failState

	second    time.Time
	turns     int
	tcpTurns  int
	netTurns  map[string]int
	hostTurns map[string]int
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
		max: room, perHost: perHost, rate: max(room/roomSeconds, minTurns), now: time.Now, store: store,
		networks: map[string]int{}, fails: map[string]*failState{},
		netTurns: map[string]int{}, hostTurns: map[string]int{},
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
	if !g.turnLocked(t, now) {
		return nil
	}
	if g.count(g.waiting, mine) >= g.perHost {
		g.evictLocked(g.waiting, mine)
	}
	onTCP := func(o *ticket) bool { return o.tcp }
	if tcp && g.count(g.waiting, onTCP) >= max(g.max/2, 1) && !g.makeRoomLocked(now, onTCP) {
		return nil
	}
	if len(g.waiting) >= g.max && !g.makeRoomLocked(now, func(*ticket) bool { return true }) {
		return nil
	}
	g.waiting = append(g.waiting, t)
	g.networks[t.network]++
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

func (g *gate) turnLocked(t *ticket, now time.Time) bool {
	if d := now.Sub(g.second); d >= time.Second || d < 0 {
		g.second, g.turns, g.tcpTurns = now, 0, 0
		clear(g.netTurns)
		clear(g.hostTurns)
	}
	full := func(turns, rate int) bool {
		return turns >= rate || turns >= rate/2 && g.hostTurns[t.host] >= hostTurns || turns >= rate*3/4 && g.netTurns[t.network] >= networkTurns
	}
	if full(g.turns, g.rate) || t.tcp && full(g.tcpTurns, g.rate/2) {
		return false
	}
	g.turns++
	if t.tcp {
		g.tcpTurns++
	}
	g.netTurns[t.network]++
	g.hostTurns[t.host]++
	return true
}

func (g *gate) makeRoomLocked(now time.Time, is func(*ticket) bool) bool {
	served := func(t *ticket) bool { return is(t) && now.Sub(t.at) >= roomSeconds*time.Second }
	if !slices.ContainsFunc(g.waiting, served) {
		return false
	}
	g.evictLocked(g.waiting, g.crowdLocked(served))
	return true
}

func (g *gate) crowdLocked(is func(*ticket) bool) func(*ticket) bool {
	most := 0
	for _, t := range g.waiting {
		if is(t) {
			most = max(most, g.networks[t.network])
		}
	}
	return func(t *ticket) bool { return is(t) && g.networks[t.network] == most }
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
	if g.networks[t.network]--; g.networks[t.network] <= 0 {
		delete(g.networks, t.network)
	}
}

func (g *gate) busy() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.waiting) >= max(g.max/4, 1) || g.turns >= g.rate/4 && g.now().Sub(g.second) < time.Second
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
