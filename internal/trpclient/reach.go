package trpclient

import (
	"context"
	"crypto/ed25519"
	"errors"
	"net/url"
	"time"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/reach"
	"tuios.dev/trp/relay"
	"tuios.dev/trp/transport"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/invisible"
	"github.com/Gaurav-Gosain/tuios/internal/trpinfo"
)

const (
	relayWait = 15 * time.Second

	silentRelayWait  = 3 * time.Second
	silentDirectWait = time.Second
	relayAfter       = time.Second
	relayRest        = 5 * time.Second
	directFirst      = 3 * time.Second
	directSoon       = 10 * time.Second
	directMax        = 5 * time.Minute
	directDial       = 10 * time.Second
	reachKey         = "reach_key"
)

// ConfigRelays are the relays of [trp.reach] in the config of this user.
func ConfigRelays() ([]reach.Relay, error) {
	cfg, err := config.LoadUserConfig()
	if err != nil {
		return nil, err
	}
	out := make([]reach.Relay, 0, len(cfg.TRP.Reach.Relays))
	for _, r := range cfg.TRP.Reach.Relays {
		norm, err := relay.NormalizeURL(r.URL)
		if err != nil {
			return nil, errfmt.Errorf("the relay URL %q in [trp.reach] is not valid. Write it as https://HOST/tuios/relay: %w", r.URL, err)
		}
		rl := reach.Relay{URL: norm, STUN: r.STUN}
		if r.Pin != "" {
			if rl.Pin, err = transport.ParsePin(r.Pin); err != nil {
				return nil, errfmt.Errorf("the pin of the relay %s in [trp.reach] is not valid: %w", r.URL, err)
			}
		}
		out = append(out, rl)
	}
	if len(out) > reach.MaxRelays {
		return nil, errfmt.Errorf("[trp.reach] names %d relays. Name at most %d", len(out), reach.MaxRelays)
	}
	return out, nil
}

// RelayKey is the key that names this machine on a relay when it connects as a
// client. It is made on the first use.
func RelayKey() (ed25519.PrivateKey, error) {
	seed, err := trpinfo.Secret(reachKey, ed25519.SeedSize)
	if err != nil {
		return nil, errfmt.Errorf("cannot read the relay key of this client: %w", err)
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

// UseRelays gives opts the relays of [trp.reach], and the relays and the ticket
// kept for the server t. It changes nothing when no relay is known.
func (opts *Options) UseRelays(t Target) error {
	configured, err := ConfigRelays()
	if err != nil {
		return err
	}
	opts.Configured = configured
	node := t.Node
	if node.IsZero() {
		if node, err = nodeAt(t.DialAddr()); err != nil {
			return err
		}
	}
	if !node.IsZero() {
		k, _, err := LookupNode(node)
		if err != nil {
			return err
		}
		opts.Node = node
		opts.Relays = pickRelays(k.Relays, configured)
		if len(opts.Relays) == 0 {
			opts.Relays = configured
		}
		if opts.Ticket, err = LookupTicket(node); err != nil {
			return err
		}
	}
	if len(opts.Relays) == 0 && len(configured) == 0 {
		return nil
	}
	opts.RelayKey, err = RelayKey()
	return err
}

func pickRelays(urls []string, configured []reach.Relay) []reach.Relay {
	known := make(map[string]reach.Relay, len(configured))
	for _, r := range configured {
		known[r.URL] = r
	}
	var out []reach.Relay
	for _, u := range urls {
		norm, err := relay.NormalizeURL(u)
		if err != nil || len(out) == reach.MaxRelays || invisible.OneLine(norm) != norm {
			continue
		}
		r, ok := known[norm]
		if !ok {
			r = reach.Relay{URL: norm}
		}
		out = append(out, r)
	}
	return out
}

func nodeAt(addr string) (transport.NodeID, error) {
	nodes, err := readNodes()
	if err != nil || addr == "" {
		return transport.NodeID{}, err
	}
	pin, ok, err := LookupPin(addr)
	if err != nil || !ok {
		return transport.NodeID{}, err
	}
	for n, k := range nodes {
		if k.Addr == addr && n.Pin() == pin {
			return n, nil
		}
	}
	return transport.NodeID{}, nil
}

// Keep saves what the server of c gave for the next connection: its node id
// with addr, its relays and its relay ticket.
func (c *Client) Keep(addr string) error {
	n := c.Node()
	if n.IsZero() {
		return nil
	}
	relays, ticket := c.Relays()
	if relays == nil {
		relays = []string{}
	}
	if err := SaveNode(KnownNode{Node: n, Relays: relays, Addr: addr}); err != nil {
		return err
	}
	if len(ticket) == 0 {
		return nil
	}
	return SaveTicket(n, ticket)
}

type relayPaths struct {
	node  transport.NodeID
	list  []reach.Relay
	tick  []byte
	pc    *reach.PathConn
	pt    *transport.PacketTransport
	meet  *reach.Meeting
	dials int
}

func (c *Client) learnRelays(node transport.NodeID, urls []string, ticket []byte) {
	if c.opts.RelayKey == nil || node.IsZero() {
		return
	}
	if l := pickRelays(urls, c.opts.Configured); len(l) > 0 {
		c.reach.node, c.reach.list = node, l
	}
	if len(ticket) == 0 {
		return
	}
	c.reach.tick = ticket
	if c.reach.pc != nil {
		go func(pc *reach.PathConn) { _ = pc.AddTicket(ticket) }(c.reach.pc)
	}
}

func (c *Client) hasRelays() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.reach.list) > 0
}

func (c *Client) takePaths() (*reach.PathConn, *transport.PacketTransport, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	r := &c.reach
	if r.node.IsZero() || c.opts.RelayKey == nil {
		return nil, nil, errors.New("a connection through a relay needs the node id of the server and a relay key")
	}
	if c.ctx.Err() != nil {
		return nil, nil, ErrClosed
	}
	if r.pc == nil {
		pc, err := newPaths(reach.Config{Key: c.opts.RelayKey, Relays: r.list, Build: c.opts.Build, Logf: c.opts.Logf})
		if err != nil {
			return nil, nil, err
		}
		if len(r.tick) > 0 {
			if err := pc.AddTicket(r.tick); err != nil {
				c.opts.Logf("trp: the kept relay ticket is not valid: %v", err)
			}
		}
		r.pc, r.pt = pc, transport.NewPacketTransport(pc)
	}
	r.dials++
	return r.pc, r.pt, nil
}

func (c *Client) givePaths() {
	c.mu.Lock()
	c.reach.dials--
	c.mu.Unlock()
}

func (c *Client) closePaths(force bool) {
	c.mu.Lock()
	r := &c.reach
	busy := r.dials > 0
	if c.conn != nil {
		if _, relayed := c.conn.RemoteAddr().(reach.NodeAddr); relayed {
			busy = true
		}
	}
	if r.pc == nil || busy && !force {
		c.mu.Unlock()
		return
	}
	pc, pt := r.pc, r.pt
	r.pc, r.pt, r.meet = nil, nil, nil
	c.mu.Unlock()
	_ = pt.Close()
	_ = pc.Close()
}

type dialed struct {
	conn transport.Conn
	err  error
}

func (c *Client) dialPaths(ctx context.Context) (transport.Conn, error) {
	return c.racePaths(ctx, c.Down() > 0)
}

func (c *Client) racePaths(ctx context.Context, fresh bool) (transport.Conn, error) {
	if c.opts.Addr == "" {
		return c.dialRelay(ctx)
	}
	dctx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make(chan dialed, 2)
	left := 1
	d, delay := c.dialer, relayAfter
	if fresh {
		d, delay = c.freshDialer(), 25*time.Millisecond
	}
	go func() {
		conn, err := dial(dctx, d, c.opts.Addr)
		results <- dialed{conn, err}
	}()
	relayed := false
	viaRelay := func() {
		if relayed {
			return
		}
		relayed = true
		left++
		go func() {
			conn, err := c.dialRelay(dctx)
			results <- dialed{conn, err}
		}()
	}
	head := time.NewTimer(delay)
	defer head.Stop()
	c.mu.Lock()
	last := c.conn
	c.mu.Unlock()
	if last != nil {
		if _, ok := last.RemoteAddr().(reach.NodeAddr); ok {
			viaRelay()
		}
	}
	var errs []error
	for {
		select {
		case <-head.C:
			viaRelay()
		case r := <-results:
			left--
			if r.err == nil {
				go func() {
					for range left {
						if o := <-results; o.conn != nil {
							_ = o.conn.CloseWithError(0, "another path won")
						}
					}
				}()
				return r.conn, nil
			}
			errs = append(errs, r.err)
			viaRelay()
			if left == 0 {
				return nil, errors.Join(errs...)
			}
		}
	}
}

func (c *Client) dialRelay(ctx context.Context) (transport.Conn, error) {
	pc, pt, err := c.takePaths()
	if err != nil {
		return nil, err
	}
	defer c.givePaths()
	c.mu.Lock()
	node := c.reach.node
	c.mu.Unlock()
	pc.Hurry()
	wctx, cancel := context.WithTimeout(ctx, relayWait)
	err = waitUp(wctx, pc)
	cancel()
	if err != nil {
		return nil, errfmt.Errorf("cannot connect to a relay of %s: %w", node, err)
	}
	start := time.Now()
	dctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	go func() {
		for {
			changed := pc.Changed()
			if g, ok := pc.Gone(node); ok && !g.At.Before(start) {
				stop(goneError(g))
				return
			}
			select {
			case <-changed:
			case <-dctx.Done():
				return
			}
		}
	}()
	conn, err := dialPacket(dctx, c.dialer, pt, reach.NodeAddr{Node: node})
	if err == nil {
		select {
		case <-conn.HandshakeComplete():
			return conn, nil
		case <-conn.Context().Done():
			err = causeOf(conn)
		case <-dctx.Done():
			err = dctx.Err()
			_ = conn.CloseWithError(0, "")
		}
	}
	if cause := context.Cause(dctx); cause != nil && !errors.Is(cause, context.Canceled) {
		return nil, cause
	}
	return nil, err
}

func goneError(g reach.Gone) error {
	host := relayHost(g.URL)
	switch g.Reason {
	case relay.GoneNotHomed:
		return errfmt.Errorf("the server is not connected to the relay %s. Make sure that 'tuios server' runs there with this relay in [trp.reach]", host)
	case relay.GoneTicketRefused:
		return errfmt.Errorf("the relay %s does not let this machine send to the server. Add the node id of this machine to the allow file of the relay ('tuios relay id' prints it)", host)
	default:
		return errfmt.Errorf("the relay %s cannot reach the server: %s", host, g.Reason)
	}
}

func relayHost(s string) string {
	if u, err := url.Parse(s); err == nil && u.Host != "" {
		return u.Host
	}
	return s
}

// Path says how the packets of a connection go.
type Path struct {
	// Relay is HOST:PORT of the relay that carries them, or "" for a direct
	// path.
	Relay string
	// Remote is the address that this machine sends to.
	Remote string
}

func (c *Client) path(conn transport.Conn) Path {
	na, ok := conn.RemoteAddr().(reach.NodeAddr)
	if !ok {
		return Path{Remote: conn.RemoteAddr().String()}
	}
	c.mu.Lock()
	pc := c.reach.pc
	c.mu.Unlock()
	if pc == nil {
		return Path{Relay: "not connected"}
	}
	if a, ok := pc.Direct(na); ok {
		return Path{Remote: a.String()}
	}
	if via := pc.Route(na); via != "" {
		return Path{Relay: via, Remote: via}
	}
	return Path{Relay: "not connected"}
}

func (c *Client) pathText(conn transport.Conn) string {
	if !c.hasRelays() {
		return ""
	}
	if p := c.path(conn); p.Relay != "" {
		return " through the relay " + p.Relay
	}
	return ", direct"
}

func (c *Client) tellPath() {
	if c.opts.OnConnect != nil {
		c.opts.OnConnect(c.Status().Text)
	}
}

func grow(d, first time.Duration) time.Duration {
	if d == 0 {
		return first
	}
	return min(2*d, directMax)
}

func (c *Client) improve(conn transport.Conn, ctl *control, punch bool, old transport.Conn) {
	na, ok := conn.RemoteAddr().(reach.NodeAddr)
	if !ok {
		c.watchDirect(conn)
		return
	}
	c.mu.Lock()
	pc := c.reach.pc
	c.mu.Unlock()
	if pc == nil {
		return
	}
	var met *reach.Meeting
	if punch {
		m, err := meet(pc, conn)
		if err == nil {
			defer m.End()
			met = m
			c.mu.Lock()
			c.reach.meet = m
			c.mu.Unlock()
		}
	}
	const never = 24 * time.Hour
	now := time.Now()
	nextOffer, nextDial := now, now.Add(directFirst)
	var recoverUntil time.Time
	if old != nil {
		if _, via := old.RemoteAddr().(reach.NodeAddr); !via {
			recoverUntil = now.Add(30 * time.Second)
			nextDial = now.Add(retryGap)
		}
	}
	var offerGap, dialGap time.Duration
	was := false
	for {
		changed := pc.Changed()
		_, direct := pc.Direct(na)
		now = time.Now()
		if direct != was {
			was = direct
			offerGap, dialGap = 0, 0
			nextOffer, nextDial = now, now.Add(directFirst)
			c.tellPath()
		}
		wait := never
		if !direct {
			if met != nil && !now.Before(nextOffer) {
				if body, err := offerPaths(c.ctx, met); err == nil {
					_ = ctl.Send(frame.TypePaths, body)
				}
				offerGap = grow(offerGap, directFirst)
				nextOffer = time.Now().Add(offerGap)
			}
			if c.opts.Addr != "" && !now.Before(nextDial) {
				limit, gap := directProbe(now.Before(recoverUntil), dialGap)
				if c.moveDirect(conn, limit) {
					return
				}
				dialGap = gap
				nextDial = time.Now().Add(dialGap)
			}
			if met != nil {
				wait = min(wait, time.Until(nextOffer))
			}
			if c.opts.Addr != "" {
				wait = min(wait, time.Until(nextDial))
			}
		}
		t := time.NewTimer(max(wait, 0))
		select {
		case <-c.ctx.Done():
			t.Stop()
			return
		case <-conn.Context().Done():
			t.Stop()
			return
		case <-changed:
			t.Stop()
		case <-t.C:
		}
	}
}

func (c *Client) watchDirect(conn transport.Conn) {
	rest := time.NewTimer(relayRest)
	defer rest.Stop()
	var silence <-chan struct{}
	if s, ok := conn.(transport.Silent); ok && c.opts.Once {
		silence = s.Silence()
	}
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-conn.Context().Done():
			return
		case <-rest.C:
			c.closePaths(false)
			if silence == nil {
				return
			}
		case _, ok := <-silence:
			if !ok || c.moveRelay(conn, relayWait) {
				return
			}
		}
	}
}

func (c *Client) moveSilent(from transport.Conn) bool {
	relays := c.hasRelays()
	limit := silentDirectWait
	if relays {
		limit = silentRelayWait
	}
	ctx, cancel := context.WithTimeout(c.ctx, limit)
	defer cancel()
	var conn transport.Conn
	var err error
	switch {
	case c.opts.Dial != nil:
		conn, err = c.open(ctx, false)
	case relays:
		conn, err = c.racePaths(ctx, true)
	case c.opts.Addr != "":
		conn, err = dial(ctx, c.freshDialer(), c.opts.Addr)
	default:
		return false
	}
	if err != nil {
		return false
	}
	moveCtx, stop := context.WithTimeout(c.ctx, silentRelayWait)
	defer stop()
	return c.moved(moveCtx, from, conn, "trp: the connection to %s went silent. A new connection carries the session")
}

func (c *Client) moveRelay(from transport.Conn, limit time.Duration) bool {
	ctx, cancel := context.WithTimeout(c.ctx, limit)
	defer cancel()
	conn, err := c.dialRelay(ctx)
	if err != nil {
		return false
	}
	return c.moved(ctx, from, conn, "trp: the direct connection to %s went silent. The relay carries the session")
}

func directProbe(recovering bool, gap time.Duration) (time.Duration, time.Duration) {
	if recovering {
		return 750 * time.Millisecond, 200 * time.Millisecond
	}
	if gap < directSoon {
		gap = 0
	}
	return directDial, grow(gap, directSoon)
}

func (c *Client) moveDirect(from transport.Conn, limit time.Duration) bool {
	ctx, cancel := context.WithTimeout(c.ctx, limit)
	defer cancel()
	conn, err := dial(ctx, c.freshDialer(), c.opts.Addr)
	if err != nil {
		return false
	}
	moveCtx, stop := context.WithTimeout(c.ctx, directDial)
	defer stop()
	return c.moved(moveCtx, from, conn, "trp: moved the session to %s from the relay to a direct connection")
}
