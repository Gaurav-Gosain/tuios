package reach

import (
	"context"
	"crypto/ed25519"
	"crypto/x509"
	"errors"
	"math/rand/v2"
	"net"
	"net/url"
	"os"
	"slices"
	"sync"
	"time"

	"tuios.dev/trp/relay"
	"tuios.dev/trp/transport"
)

// Network is the network name of a NodeAddr.
const Network = "tuios"

// MaxRelays is the most relays one PathConn uses.
const MaxRelays = 3

// NodeAddr is the address of a peer as quic-go sees it: its node id. It
// stays the same while the path under it changes.
type NodeAddr struct {
	Node transport.NodeID
	// Lane tells the connections of one client node apart. It is 0 for a
	// server.
	Lane uint64
}

// Network returns "tuios".
func (a NodeAddr) Network() string { return Network }

// String returns the node id in text form.
func (a NodeAddr) String() string { return a.Node.String() }

// Relay names one relay and how to check its TLS key.
type Relay struct {
	// URL is the relay URL, https://HOST[:PORT]/PATH.
	URL string
	// Pin is the pin of a relay with a self-signed key. Without it the
	// relay key is checked with RootCAs or the system roots.
	Pin     transport.Pin
	RootCAs *x509.CertPool
	// STUN is a STUN server, HOST:PORT, that tells this peer its public
	// address. Empty asks the relay itself, when it says that it answers STUN.
	STUN string
}

// Config sets up a PathConn.
type Config struct {
	// Key is the node key of this peer. A server uses its TRP server key, so
	// its node id gives its pin.
	Key ed25519.PrivateKey
	// Home asks each relay to route the packets for this node here. A server
	// homes. A client does not.
	Home bool
	// Relays are the relays to use, at most MaxRelays.
	Relays []Relay
	// Build names the software, for the relay's log.
	Build string
	// Logf, when set, gets one line for each relay connection that comes up
	// or goes down.
	Logf func(format string, args ...any)
	// Dial opens the TCP connection to a relay. Nil uses a net.Dialer.
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)
}

// Errors of a PathConn.
var (
	ErrNoRelay   = errors.New("trp/reach: no relay is given")
	ErrNotNode   = errors.New("trp/reach: the address is not a node address")
	ErrNoPath    = errors.New("trp/reach: no relay is connected")
	errNoMeeting = errors.New("trp/reach: the connection does not go through this PathConn")
	errTooLarge  = errors.New("trp/reach: the packet is too large for a relay")
)

const (
	inboxLen     = 1024
	maxGone      = 256
	maxRoutes    = 4096
	dialTimeout  = 15 * time.Second
	backoffFirst = 250 * time.Millisecond
	backoffMax   = 5 * time.Second
	restartMax   = 10 * time.Second
	steadyAfter  = 5 * time.Second
	healthEvery  = time.Minute
)

type packet struct {
	from NodeAddr
	data []byte
}

// Gone is what the relays last said about a peer they cannot reach.
type Gone struct {
	Reason relay.GoneReason
	URL    string
	At     time.Time
}

// PathConn is a net.PacketConn over relays and direct UDP paths. quic-go
// reads and writes it with NodeAddr addresses. A packet goes on the direct path
// that a Meeting found, and else through a relay. A write to a peer with no
// path is dropped, as UDP drops it, and QUIC sends the packet again later.
type PathConn struct {
	cfg  Config
	node transport.NodeID
	lane uint64

	in     chan packet
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu       sync.Mutex
	links    []*link
	routes   map[NodeAddr]*link
	tickets  map[transport.NodeID][]byte
	changed  chan struct{}
	deadline time.Time
	wake     chan struct{}
	direct
}

type link struct {
	relay Relay
	url   string
	host  string
	c     *relay.Client
	err   error
	gone  map[transport.NodeID]Gone

	toldHealth time.Time
}

// New starts a PathConn. It connects to each relay in the background and
// connects again after a loss, until Close.
func New(cfg Config) (*PathConn, error) {
	if len(cfg.Key) != ed25519.PrivateKeySize {
		return nil, errors.New("trp/reach: the node key is not an ed25519 private key")
	}
	if len(cfg.Relays) == 0 {
		return nil, ErrNoRelay
	}
	if len(cfg.Relays) > MaxRelays {
		cfg.Relays = cfg.Relays[:MaxRelays]
	}
	if cfg.Logf == nil {
		cfg.Logf = func(string, ...any) {}
	}
	p := &PathConn{
		cfg:     cfg,
		node:    relay.NodeOf(cfg.Key),
		lane:    1 + rand.Uint64N(1<<53),
		in:      make(chan packet, inboxLen),
		routes:  map[NodeAddr]*link{},
		tickets: map[transport.NodeID][]byte{},
		changed: make(chan struct{}),
		wake:    make(chan struct{}),
		direct:  newDirect(),
	}
	for _, r := range cfg.Relays {
		norm, err := relay.NormalizeURL(r.URL)
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(p.links, func(l *link) bool { return l.url == norm }) {
			continue
		}
		u, _ := url.Parse(norm)
		p.links = append(p.links, &link{relay: r, url: norm, host: u.Host})
	}
	p.ctx, p.cancel = context.WithCancel(context.Background())
	for _, l := range p.links {
		p.wg.Go(func() { p.run(l) })
	}
	return p, nil
}

// Node is the node id of this peer.
func (p *PathConn) Node() transport.NodeID { return p.node }

func (p *PathConn) notifyLocked() {
	close(p.changed)
	p.changed = make(chan struct{})
}

// Changed is closed at the next change of a relay connection or of what a
// relay said about a peer. Call it again for the change after that.
func (p *PathConn) Changed() <-chan struct{} {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.changed
}

// Up reports whether at least one relay is connected.
func (p *PathConn) Up() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.upLocked()
}

func (p *PathConn) upLocked() bool {
	for _, l := range p.links {
		if l.c != nil {
			return true
		}
	}
	return false
}

// WaitUp waits until at least one relay is connected. It returns the
// error of the last attempt when ctx ends first.
func (p *PathConn) WaitUp(ctx context.Context) error {
	for {
		ch := p.Changed()
		if p.Up() {
			return nil
		}
		select {
		case <-ch:
		case <-p.ctx.Done():
			return net.ErrClosed
		case <-ctx.Done():
			if err := p.lastErr(); err != nil {
				return err
			}
			return ctx.Err()
		}
	}
}

func (p *PathConn) lastErr() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	var errs []error
	for _, l := range p.links {
		if l.err != nil {
			errs = append(errs, errors.New(l.url+": "+l.err.Error()))
		}
	}
	return errors.Join(errs...)
}

// Gone reports the oldest outstanding failure once all available relays
// report node missing. Its time tells a caller whether all failed since
// the current dial began. A relay on its first dial still has a chance.
func (p *PathConn) Gone(node transport.NodeID) (Gone, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	var oldest Gone
	for _, l := range p.links {
		if l.c == nil && l.err != nil {
			continue
		}
		g, ok := l.gone[node]
		if !ok {
			return Gone{}, false
		}
		if oldest.At.IsZero() || g.At.Before(oldest.At) {
			oldest = g
		}
	}
	return oldest, !oldest.At.IsZero()
}

// Route names the relay that carries the packets to peer when there is no
// direct path, as HOST:PORT, or "" when no relay is connected.
func (p *PathConn) Route(peer NodeAddr) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if l := p.routeLocked(peer); l != nil {
		return l.host
	}
	return ""
}

func (p *PathConn) routeLocked(peer NodeAddr) *link {
	if l := p.routes[peer]; l != nil && l.c != nil {
		return l
	}
	var retry *link
	for _, l := range p.links {
		if l.c == nil {
			continue
		}
		g, failed := l.gone[peer.Node]
		if !failed {
			return l
		}
		if retry == nil || g.At.Before(retry.gone[peer.Node].At) {
			retry = l
		}
	}
	return retry
}

// AddTicket keeps a ticket that a server signed for this node, and gives
// it to each relay now and after each new connection. A newer ticket of
// the same server replaces the older one.
func (p *PathConn) AddTicket(ticket []byte) error {
	t, err := relay.ParseTicket(ticket)
	if err != nil {
		return err
	}
	if t.Subject != p.node {
		return relay.ErrTicketSubject
	}
	ticket = append([]byte(nil), ticket...)
	p.mu.Lock()
	p.tickets[t.Issuer] = ticket

	var live []*relay.Client
	for _, l := range p.links {
		delete(l.gone, t.Issuer)
		if l.c != nil {
			live = append(live, l.c)
		}
	}
	p.mu.Unlock()
	for _, c := range live {
		_ = c.SendTicket(ticket)
	}
	return nil
}

func (p *PathConn) run(l *link) {
	wait := time.Duration(0)
	fails := 0
	for {
		if wait > 0 {
			select {
			case <-p.ctx.Done():
				return
			case <-time.After(wait):
			case <-p.now:
			}
		}
		if p.ctx.Err() != nil {
			return
		}
		ctx, cancel := context.WithTimeout(p.ctx, dialTimeout)
		c, err := relay.Dial(ctx, relay.ClientConfig{
			URL: l.url, Key: p.cfg.Key, Home: p.cfg.Home, Lane: p.lane, Pin: l.relay.Pin, RootCAs: l.relay.RootCAs,
			Build: p.cfg.Build, Dial: p.cfg.Dial,
		})
		cancel()
		if err != nil {
			if p.ctx.Err() != nil {
				return
			}
			p.mu.Lock()
			first := l.err == nil || l.err.Error() != err.Error()
			l.err = err
			p.notifyLocked()
			p.mu.Unlock()
			if first {
				p.cfg.Logf("trp: cannot connect to the relay %s: %v", l.url, err)
			}
			wait = backoff(fails)
			fails++
			continue
		}
		began := time.Now()
		p.mu.Lock()
		tickets := make([][]byte, 0, len(p.tickets))
		for _, t := range p.tickets {
			tickets = append(tickets, t)
		}
		p.mu.Unlock()
		for _, t := range tickets {
			_ = c.SendTicket(t)
		}
		p.mu.Lock()
		l.gone = make(map[transport.NodeID]Gone)
		l.c, l.err = c, nil
		p.notifyLocked()
		p.mu.Unlock()
		if p.cfg.Home {
			p.cfg.Logf("trp: homed on the relay %s", l.url)
		} else {
			p.cfg.Logf("trp: connected to the relay %s", l.url)
		}
		var restarting bool
		wait, restarting = p.serve(l, c)
		if time.Since(began) >= steadyAfter {
			fails = 0
		}
		wait = max(wait, backoff(fails))
		fails++
		_ = c.Close()
		p.mu.Lock()
		l.c = nil
		l.err = c.Err()
		for n, r := range p.routes {
			if r == l {
				delete(p.routes, n)
			}
		}
		p.notifyLocked()
		p.mu.Unlock()
		if p.ctx.Err() != nil {
			return
		}
		if !restarting {
			p.cfg.Logf("trp: lost the relay %s: %v. Connecting again", l.url, c.Err())
		}
	}
}

func backoff(fails int) time.Duration {
	d := min(backoffFirst<<min(fails, 5), backoffMax)
	return d + rand.N(d/4+1)
}

func (p *PathConn) serve(l *link, c *relay.Client) (time.Duration, bool) {
	stop := context.AfterFunc(p.ctx, func() { _ = c.Close() })
	defer stop()
	for ev := range c.Events() {
		switch ev.Kind {
		case relay.EventPacket:
			p.mu.Lock()
			from := NodeAddr{Node: ev.Peer, Lane: ev.Lane}
			if p.routes[from] != l {
				if len(p.routes) >= maxRoutes {
					clear(p.routes)
				}
				p.routes[from] = l
			}
			if _, ok := l.gone[ev.Peer]; ok {
				delete(l.gone, ev.Peer)
				p.notifyLocked()
			}
			p.mu.Unlock()
			select {
			case p.in <- packet{from: from, data: ev.Packet}:
			default:
			}
		case relay.EventPeerGone:
			p.mu.Lock()
			if len(l.gone) >= maxGone {
				clear(l.gone)
			}
			l.gone[ev.Peer] = Gone{Reason: ev.Reason, URL: l.url, At: time.Now()}
			if from := (NodeAddr{Node: ev.Peer, Lane: ev.Lane}); p.routes[from] == l {
				delete(p.routes, from)
			}
			p.notifyLocked()
			p.mu.Unlock()
		case relay.EventHealth:
			if ev.Text != "" && time.Since(l.toldHealth) >= healthEvery {
				l.toldHealth = time.Now()
				p.cfg.Logf("trp: the relay %s says: %s", l.url, ev.Text)
			}
		case relay.EventRestarting:
			wait := time.Duration(min(ev.Restarting.ReconnectInMS, uint64(restartMax/time.Millisecond))) * time.Millisecond
			p.cfg.Logf("trp: the relay %s restarts. Connecting again in %s", l.url, wait)
			return wait + rand.N(wait/4+1), true
		}
	}
	return backoffFirst, false
}

// ReadFrom reads the next packet from any relay. The address is the
// NodeAddr of its sender.
func (p *PathConn) ReadFrom(b []byte) (int, net.Addr, error) {
	for {
		p.mu.Lock()
		dl, wake := p.deadline, p.wake
		p.mu.Unlock()
		var timer *time.Timer
		var timeout <-chan time.Time
		if !dl.IsZero() {
			d := time.Until(dl)
			if d <= 0 {
				return 0, nil, os.ErrDeadlineExceeded
			}
			timer = time.NewTimer(d)
			timeout = timer.C
		}
		n, from, again, err := p.read(b, wake, timeout)
		if timer != nil {
			timer.Stop()
		}
		if !again {
			return n, from, err
		}
	}
}

func (p *PathConn) read(b []byte, wake <-chan struct{}, timeout <-chan time.Time) (int, net.Addr, bool, error) {
	select {
	case pk := <-p.in:
		return copy(b, pk.data), pk.from, false, nil
	case <-p.ctx.Done():
		return 0, nil, false, net.ErrClosed
	case <-timeout:
		return 0, nil, false, os.ErrDeadlineExceeded
	case <-wake:
		return 0, nil, true, nil
	}
}

// WriteTo sends b to the node that addr names: on the direct path to it, else
// through the relay that last carried a packet from it, else through the
// first live relay that has not reported the peer missing. When all have
// reported it missing, retry the oldest failure.
func (p *PathConn) WriteTo(b []byte, addr net.Addr) (int, error) {
	peer, ok := addr.(NodeAddr)
	if !ok {
		return 0, ErrNotNode
	}
	if len(b) > relay.MaxPacket {
		return 0, errTooLarge
	}
	if p.ctx.Err() != nil {
		return 0, net.ErrClosed
	}
	if p.writeDirect(b, peer) {
		return len(b), nil
	}
	p.mu.Lock()
	l := p.routeLocked(peer)
	var c *relay.Client
	if l != nil {
		c = l.c
	}
	p.mu.Unlock()
	if c != nil {
		_ = c.Send(peer.Node, peer.Lane, b)
	}
	return len(b), nil
}

// Close ends every relay connection and every direct path.
func (p *PathConn) Close() error {
	p.cancel()
	p.closeDirect()
	p.wg.Wait()
	return nil
}

// LocalAddr is the NodeAddr of this peer.
func (p *PathConn) LocalAddr() net.Addr { return NodeAddr{Node: p.node} }

// SetDeadline sets the read deadline. Writes do not block on the network
// for long, so they take no deadline.
func (p *PathConn) SetDeadline(t time.Time) error { return p.SetReadDeadline(t) }

// SetReadDeadline sets the time at which a ReadFrom that waits returns
// os.ErrDeadlineExceeded. quic-go uses it to stop its read loop.
func (p *PathConn) SetReadDeadline(t time.Time) error {
	p.mu.Lock()
	p.deadline = t
	close(p.wake)
	p.wake = make(chan struct{})
	p.mu.Unlock()
	return nil
}

// SetWriteDeadline does nothing.
func (p *PathConn) SetWriteDeadline(time.Time) error { return nil }

// SetReadBuffer does nothing. quic-go asks for it, and without it quic-go
// logs a warning about UDP buffer sizes that do not apply to a relay.
func (p *PathConn) SetReadBuffer(int) error { return nil }

// SetWriteBuffer does nothing, for the same reason as SetReadBuffer.
func (p *PathConn) SetWriteBuffer(int) error { return nil }
