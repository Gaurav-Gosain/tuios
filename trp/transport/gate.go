package transport

import (
	"context"
	"errors"
	"io"
	"net"
	"slices"
	"sync"
	"time"
)

// Default limits on connections that have not proved a key. sshd has the
// same kind of limit in MaxStartups.
const (
	// DefaultMaxPending is the most connections a listener holds before Admit,
	// from all addresses. Half of them are only for addresses that signed in
	// before. One costs up to 100 KB.
	DefaultMaxPending = 1024
	// DefaultMaxPendingPerHost is the most connections a listener holds
	// before Admit from one IP address, or from one /56 for IPv6. An address
	// that signed in before is an exact IPv4 address or an IPv6 /64.
	DefaultMaxPendingPerHost = 8
)

const (
	knownPerID  = 2
	keepPlace   = 4 * time.Second
	silentFor   = 30 * time.Second
	silentShare = 4
	maxSilent   = 4096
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
// it try a key. The answer can change once, when a QUIC connection ends its
// handshake and so proves its address: ask again before the first key.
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

type crowd struct{ n, silent int }

func (c *crowd) weight() int { return c.n + c.silent/silentShare }

type silence struct {
	host string
	at   time.Time
}

type pool struct {
	max      int
	waiting  []*ticket
	networks map[string]*crowd
	hosts    map[string]*crowd
	silent   []silence
}

func newPool(room int) pool {
	return pool{max: room, networks: map[string]*crowd{}, hosts: map[string]*crowd{}}
}

type gate struct {
	perHost int
	now     func() time.Time
	store   *knownStore

	mu sync.Mutex
	pool
	known    pool
	unproved map[string]*ticket
	fails    map[string]*failState
}

func newGate(room, perHost int, store *knownStore) *gate {
	if room <= 0 {
		room = DefaultMaxPending / 2
	}
	if perHost <= 0 {
		perHost = DefaultMaxPendingPerHost
	}
	if store == nil {
		store = newKnownStore("")
	}
	return &gate{
		perHost: perHost, now: time.Now, store: store,
		pool: newPool(room), known: newPool(room),
		unproved: map[string]*ticket{}, fails: map[string]*failState{},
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

func knownKey(a net.Addr) string {
	ip := addrIP(a)
	if ip == nil {
		return a.String()
	}
	if v4 := ip.To4(); v4 != nil {
		return v4.String()
	}
	return ip.Mask(net.CIDRMask(64, 128)).String()
}

func networkKey(a net.Addr) string {
	ip := addrIP(a)
	if v4 := ip.To4(); v4 != nil {
		return v4.Mask(net.CIDRMask(16, 32)).String()
	}
	return ip.Mask(net.CIDRMask(48, 128)).String()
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
	t := g.newTicket(a)
	t.tcp = tcp
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.placeLocked(t, t.at) {
		return nil
	}
	return t
}

func (g *gate) newTicket(a net.Addr) *ticket {
	t := &ticket{g: g, key: knownKey(a), host: hostKey(a), network: networkKey(a), at: g.now()}
	t.failKey = t.host
	return t
}

func (g *gate) enterUnproved(a net.Addr) *ticket {
	t := g.newTicket(a)
	t.unproved = true
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.unproved[t.host] != nil {
		return nil
	}
	g.unproved[t.host] = t
	return t
}

func (g *gate) placeLocked(t *ticket, now time.Time) bool {
	known := g.store.has(t.key, now)
	if known {
		t.failKey = "known " + t.key
	}
	if t.session != "" && g.known.give(t, t.session, t.session, knownPerID, now) {
		t.known = true
		return true
	}
	if f := g.fails[t.failKey]; f != nil && now.Sub(f.last) < backoff(f.fails) {
		if now.Sub(f.tried) < provePause && t.session == "" {
			return false
		}
		f.tried = now
		t.restricted = t.session == ""
	}
	if known && g.known.give(t, t.key, t.key, g.perHost, now) {
		t.known = true
		return true
	}
	return g.give(t, t.network, t.host, g.perHost, now)
}

func (p *pool) give(t *ticket, network, host string, perHost int, now time.Time) bool {
	p.forgetSilent(now)
	netCrowd, hostCrowd := joinCrowd(p.networks, network), joinCrowd(p.hosts, host)
	if (hostCrowd.n >= perHost || len(p.waiting) >= p.max) && !p.takePlace(netCrowd, hostCrowd, perHost, now) {
		return false
	}
	after := slices.IndexFunc(p.waiting, func(o *ticket) bool { return o.at.After(t.at) })
	if after < 0 {
		after = len(p.waiting)
	}
	p.waiting = slices.Insert(p.waiting, after, t)
	p.networks[network], p.hosts[host] = netCrowd, hostCrowd
	netCrowd.n++
	hostCrowd.n++
	t.in, t.network, t.host, t.netCrowd, t.hostCrowd = p, network, host, netCrowd, hostCrowd
	return true
}

func (p *pool) takePlace(netCrowd, hostCrowd *crowd, perHost int, now time.Time) bool {
	outdated := func(o *ticket) bool { return now.Sub(o.at) >= keepPlace }
	if hostCrowd.n >= perHost {
		first, _ := p.ends(func(o *ticket) bool { return o.hostCrowd == hostCrowd })
		if first == nil || !outdated(first) {
			return false
		}
		p.evict(first)
		return true
	}
	first, last, free := p.payers(netCrowd, hostCrowd)
	switch {
	case first != nil && outdated(first):
		p.evict(first)
	case first != nil && free:
		p.evict(last)
	default:
		if first, _ = p.ends(outdated); first == nil {
			return false
		}
		p.evict(first)
	}
	return true
}

func (p *pool) payers(netCrowd, hostCrowd *crowd) (first, last *ticket, free bool) {
	share := func(o *ticket) int { return o.netCrowd.n + o.hostCrowd.silent/silentShare }
	most := 0
	for _, o := range p.waiting {
		most = max(most, share(o))
	}
	from := func(o *ticket) bool { return share(o) == most }
	free = netCrowd.n+1 < most
	near := !free && netCrowd.n > 0
	if near {
		from = func(o *ticket) bool { return o.netCrowd == netCrowd }
	}
	largest := 0
	for _, o := range p.waiting {
		if from(o) {
			largest = max(largest, o.hostCrowd.weight())
		}
	}
	first, last = p.ends(func(o *ticket) bool { return from(o) && o.hostCrowd.weight() == largest })
	return first, last, free || near && hostCrowd.weight()+1 < largest
}

func (p *pool) ends(is func(*ticket) bool) (first, last *ticket) {
	for _, t := range p.waiting {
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

func (p *pool) evict(t *ticket) {
	p.leave(t, t.network, t.host)
	t.loseLocked()
}

func (p *pool) leave(t *ticket, network, host string) {
	p.waiting = slices.DeleteFunc(p.waiting, func(o *ticket) bool { return o == t })
	addTo(p.networks, network, -1, 0)
	addTo(p.hosts, host, -1, 0)
}

func addTo(m map[string]*crowd, key string, places, silent int) {
	c := m[key]
	c.n += places
	c.silent += silent
	if c.n <= 0 && c.silent <= 0 {
		delete(m, key)
	}
}

func (p *pool) noteSilent(t *ticket, now time.Time) {
	addTo(p.hosts, t.host, 0, 1)
	p.silent = append(p.silent, silence{t.host, now})
}

func (p *pool) forgetSilent(now time.Time) {
	for len(p.silent) > 0 && (len(p.silent) > maxSilent || now.Sub(p.silent[0].at) >= silentFor) {
		addTo(p.hosts, p.silent[0].host, 0, -1)
		p.silent = p.silent[1:]
	}
}

func (g *gate) wantsRetry(a net.Addr) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.unproved[hostKey(a)] != nil || len(g.unproved)+len(g.waiting)+len(g.known.waiting) >= g.max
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
	in            *pool
	key, failKey  string
	host, network string
	tcp           bool
	at            time.Time
	netCrowd      *crowd
	hostCrowd     *crowd

	shut       func()
	handshake  <-chan struct{}
	session    string
	unproved   bool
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

func (t *ticket) proveAfter(handshake <-chan struct{}, closed context.Context) {
	if t == nil {
		return
	}
	t.g.mu.Lock()
	t.handshake = handshake
	unproved := t.unproved
	t.g.mu.Unlock()
	if !unproved {
		return
	}
	go func() {
		select {
		case <-handshake:
			t.g.mu.Lock()
			defer t.g.mu.Unlock()
			t.proveLocked()
		case <-closed.Done():
		}
	}()
}

func (t *ticket) shownLocked() bool {
	if !t.unproved {
		return true
	}
	select {
	case <-t.handshake:
		return true
	default:
		return false
	}
}

func (t *ticket) forgetUnprovedLocked() {
	if t.unproved {
		t.unproved = false
		delete(t.g.unproved, t.host)
	}
}

func (t *ticket) proveLocked() bool {
	if !t.unproved || t.gone {
		return !t.unproved
	}
	if !t.shownLocked() {
		return false
	}
	t.forgetUnprovedLocked()
	t.at = t.g.now()
	if !t.g.placeLocked(t, t.at) {
		t.loseLocked()
	}
	return true
}

func (t *ticket) loseLocked() {
	t.gone, t.evicted = true, true
	if t.shut != nil {
		go t.shut()
	}
}

func (t *ticket) recognize(id string) {
	if t == nil {
		return
	}
	g := t.g
	g.mu.Lock()
	defer g.mu.Unlock()
	id = "session " + id
	if !t.proveLocked() {
		t.session = id
		return
	}
	t.restricted = false
	if t.gone || t.known {
		return
	}
	from, network, host := t.in, t.network, t.host
	if g.known.give(t, id, id, knownPerID, g.now()) {
		from.leave(t, network, host)
		t.known = true
	}
}

func (t *ticket) isRestricted() bool {
	if t == nil {
		return false
	}
	t.g.mu.Lock()
	defer t.g.mu.Unlock()
	t.proveLocked()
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
	t.gone = true
	now, shown := g.now(), t.shownLocked()
	t.forgetUnprovedLocked()
	if t.in != nil {
		if !admitted && !t.known {
			t.in.noteSilent(t, now)
		}
		t.in.leave(t, t.network, t.host)
	}
	if admitted && shown {
		if g.store.has(t.key, now) {
			t.failKey = "known " + t.key
		}
		delete(g.fails, t.failKey)
		g.store.add(t.key, now)
	}
}

func (t *ticket) fail() {
	if t == nil {
		return
	}
	t.g.mu.Lock()
	defer t.g.mu.Unlock()
	if t.proveLocked() {
		t.g.failLocked(t.failKey)
	}
}

func (t *ticket) stalled(err error) {
	if t == nil || closedByPeer(err) || errors.Is(err, io.ErrUnexpectedEOF) || t.failKey != t.host {
		return
	}
	t.g.mu.Lock()
	defer t.g.mu.Unlock()
	if !t.evicted {
		t.g.failLocked(t.failKey)
	}
}

func (t *ticket) releaseOnClose(ctx context.Context) {
	if t == nil {
		return
	}
	context.AfterFunc(ctx, func() { t.end(false) })
}
