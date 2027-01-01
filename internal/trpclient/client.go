// Package trpclient connects to a tuios daemon over TRP, the tuios remote
// protocol. A Client checks the server key against its pin, proves the SSH
// key of the user, and gives the daemon to the rest of tuios in the shapes it
// already knows: JSON verbs (Call, VerbConn), events (Subscribe), and the
// attach of a full client (Attach). It opens a new connection after a lost
// one and resumes the session, so the attach and the pane output go on with
// no gap.
package trpclient

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"
	"tuios.dev/trp/frame"
	"tuios.dev/trp/msg"
	"tuios.dev/trp/reach"
	"tuios.dev/trp/relay"
	"tuios.dev/trp/session"
	"tuios.dev/trp/transport"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/invisible"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/linkresume"
	tuiosession "github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/testknob"
	"github.com/Gaurav-Gosain/tuios/internal/trplink"
)

// Options sets up a Client.
type Options struct {
	// Addr is the server, as host:port.
	Addr string
	// Dial, when set, opens each connection in place of the client's own
	// dialer: the first one, and the one after a loss. It picks among several
	// addresses of the server, and checks the pin on each. quic asks for a
	// QUIC connection and nothing else.
	Dial func(ctx context.Context, quic bool) (transport.Conn, error)
	// Pin is the pin of the server key. The client refuses a server with
	// another key.
	Pin transport.Pin
	// Signers are the SSH keys to prove. Nil means the keys of ssh-agent and
	// of ~/.ssh.
	Signers []ssh.Signer
	// Token is an agent token. When it is set, the client gives it in place
	// of a key and loads no key.
	Token []byte
	// Build names the client in its Hello, such as its tuios version.
	Build string
	// Logf, when set, gets one line for each lost and each new connection.
	Logf func(format string, args ...any)
	// StateSync asks the server for screen state: a pane that falls behind
	// shows its newest screen instead of every byte of its output. tuios
	// connect sets it unless --state-sync=false.
	StateSync bool
	// Predict sets predictive echo. tuios connect sets PredictOn unless
	// --predict says otherwise.
	Predict Predict
	// Once makes the client give up when it loses its connection, in place
	// of connecting again.
	Once bool
	// LinkResume makes the client resume its session after a lost
	// connection and give up when the server no longer holds it. Its link
	// streams then go on across the change of connection. A host link sets
	// it.
	LinkResume bool
	// MayLink makes the client able to become a host link later (BecomeLink).
	MayLink bool
	// PreferQUIC makes a client that connected over TCP try QUIC again in the
	// background, and move the session to QUIC when it works. TCP cannot
	// outlive a change of network path, QUIC can.
	PreferQUIC bool
	// HostAttach asks the server to let a host link open attach streams. A
	// host link sets it.
	HostAttach bool
	// UpgradeAfter is the first wait before a PreferQUIC client tries QUIC.
	// Zero means 10 seconds. Each failed try doubles the wait, up to 5
	// minutes.
	UpgradeAfter time.Duration
	// Beat is how often the client pings the server. A server that is silent
	// for two beats is lost, and the client connects again. Zero means
	// session.HeartbeatInterval.
	Beat time.Duration
	// Node is the node id of the server. It is needed with Relays, and it
	// names the server when Addr is empty.
	Node transport.NodeID
	// Relays are the relays to reach the server through. With Addr too, the
	// client tries the address first. It starts with the relays when that
	// fails or takes a second, and moves back to the address when it opens.
	Relays []reach.Relay
	// Configured are the relays of the config of this machine. The client
	// takes the pin of a relay that the server names from here.
	Configured []reach.Relay
	// RelayKey is the node key of the client on a relay. The server gives a
	// ticket for it in Welcome. It is needed with Relays.
	RelayKey ed25519.PrivateKey
	// Ticket is a relay ticket that the server signed for RelayKey.
	Ticket []byte
	// OnConnect, when set, gets the status line after each new connection.
	OnConnect func(status string)
}

// ErrSessionLost reports a resume the server refused because it no longer
// held the session, for a client with LinkResume.
var ErrSessionLost = errors.New("the server no longer holds the session")

// ErrClosed reports a call on a closed Client.
var ErrClosed = errors.New("the TRP connection is closed")

// ErrLost reports a verb whose connection was lost before its answer came.
// The verb may have run.
var ErrLost = errors.New("the TRP connection was lost before the answer came. The verb may have run")

// Client is one TRP session with a tuios daemon. It is safe for use from many
// goroutines.
type Client struct {
	opts     Options
	dialer   *transport.Dialer
	signers  []ssh.Signer
	cleanup  func()
	interval time.Duration

	ctx    context.Context
	cancel context.CancelFunc
	name   string
	link   atomic.Bool

	mu     sync.Mutex
	conn   transport.Conn
	caps   uint64
	ctl    *control
	rest   bool
	up     chan struct{}
	down   chan struct{}
	token  []byte
	sid    session.SessionID
	node   transport.NodeID
	relays []string
	ticket []byte
	reach  relayPaths
	err    error

	connMu       sync.Mutex
	lostAt       time.Time
	retryNow     chan struct{}
	moves        atomic.Uint64
	linkActivity atomic.Uint64

	nextID   atomic.Uint64
	pmu      sync.Mutex
	pending  map[uint64]chan *msg.VerbResult
	incoming map[uint64]chan transport.Stream
	bridges  map[uint64]*bridge
	links    map[*linkresume.Conn]struct{}
	images   imageCache
}

// Dial connects to the server and opens a session. It fails when the first
// connection fails, such as for a key the server does not take or a server
// key that does not match the pin.
func Dial(ctx context.Context, opts Options) (*Client, error) {
	if opts.Pin.IsZero() {
		return nil, errors.New("no pin for the server key. Run 'tuios connect HOST' once over the SSH link of the host to get it")
	}
	if opts.Logf == nil {
		opts.Logf = func(string, ...any) {}
	} else {
		opts.Logf = invisible.Logf(opts.Logf)
	}
	c := &Client{
		opts:     opts,
		dialer:   &transport.Dialer{Pin: opts.Pin},
		interval: testknob.Millis("trp_beat"),
		up:       make(chan struct{}),
		retryNow: make(chan struct{}, 1),
		pending:  map[uint64]chan *msg.VerbResult{},
		incoming: map[uint64]chan transport.Stream{},
		bridges:  map[uint64]*bridge{},
		links:    map[*linkresume.Conn]struct{}{},
		cleanup:  func() {},
	}
	c.link.Store(opts.LinkResume)
	if c.interval == 0 {
		c.interval = opts.Beat
	}
	c.name = opts.Addr
	if c.name == "" {
		c.name = opts.Node.String()
	}
	c.reach.node, c.reach.list, c.reach.tick = opts.Node, opts.Relays, opts.Ticket
	c.signers = opts.Signers
	if c.signers == nil && len(opts.Token) == 0 {
		s, cleanup, err := session.LoadSigners()
		if err != nil {
			return nil, err
		}
		c.signers, c.cleanup = s, cleanup
	}
	c.ctx, c.cancel = context.WithCancel(context.Background())
	if err := c.connect(ctx); err != nil {
		c.cancel()
		c.cleanup()
		c.closePaths(true)
		return nil, err
	}
	go c.supervise()
	return c, nil
}

// Close ends the session. It first ends each attach on the server, and
// waits for that at most a short time on a slow or lost link.
func (c *Client) Close() error {
	c.pmu.Lock()
	bridges := make([]*bridge, 0, len(c.bridges))
	for _, b := range c.bridges {
		bridges = append(bridges, b)
	}
	c.pmu.Unlock()
	c.mu.Lock()
	conn := c.conn
	if c.err == nil {
		c.err = ErrClosed
	}
	c.mu.Unlock()
	if conn != nil && len(bridges) > 0 {
		rtt := conn.RTTStats().Smoothed
		flushBy := time.Now().Add(min(rtt+100*time.Millisecond, 500*time.Millisecond))
		endBy := flushBy.Add(min(2*rtt+200*time.Millisecond, time.Second))
		var wg sync.WaitGroup
		for _, b := range bridges {
			wg.Go(func() { b.detach(flushBy, endBy) })
		}
		wg.Wait()
	}
	c.cancel()
	for _, b := range bridges {
		b.end(ErrClosed)
	}
	c.failLinks(ErrClosed)
	if conn != nil {
		_ = conn.CloseWithError(session.CodeOK, "")
	}
	c.failPending()
	c.cleanup()
	c.closePaths(true)
	return nil
}

// Kind is the carrier of the connection now: quic or tcp.
func (c *Client) Kind() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		return ""
	}
	return c.conn.Kind().String()
}

// Node is the node id the server gave in its last Welcome, checked against
// the pin. It is zero when the server gave none.
func (c *Client) Node() transport.NodeID {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.node
}

// Relays are the relay URLs the server gave in its last Welcome, and the
// ticket it gave for Options.RelayKey. Both are empty when the server gave
// no node id.
func (c *Client) Relays() ([]string, []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.relays, c.ticket
}

func (c *Client) panes() []session.PaneSeq {
	c.pmu.Lock()
	defer c.pmu.Unlock()
	var out []session.PaneSeq
	for _, b := range c.bridges {
		out = append(out, b.paneSeqs()...)
	}
	return out
}

func (c *Client) open(ctx context.Context, quic bool) (transport.Conn, error) {
	switch {
	case c.opts.Dial != nil:
		conn, err := c.opts.Dial(ctx, quic)
		return conn, cleanErr(err)
	case quic:
		return dial(ctx, &transport.Dialer{Pin: c.opts.Pin, NoTCP: true}, c.opts.Addr)
	case c.hasRelays():
		return c.dialPaths(ctx)
	}
	return dial(ctx, c.dialer, c.opts.Addr)
}

func (c *Client) connect(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	for start := time.Now(); ; {
		err := c.connectOnce(ctx)
		if !errors.Is(err, transport.ErrDialRefused) {
			return err
		}
		if time.Since(start) >= transport.BusyFor || !transport.BusyPause(ctx) {
			return errfmt.Errorf("the server at %s is busy with other new connections. Try again in a minute: %w", c.name, err)
		}
	}
}

func (c *Client) connectOnce(ctx context.Context) error {
	conn, err := c.openSession(ctx)
	if err != nil {
		if errors.Is(err, transport.ErrPinMismatch) {
			if c.opts.Addr == "" {
				return errfmt.Errorf("the server key does not match node %s. Check the node ID on the server before you connect again. %w", c.name, err)
			}
			return errfmt.Errorf("the key of the server at %s does not match the pin %s. Someone may be in the path, or the server has a new key. Check the server with 'tuios server pin' and run 'tuios connect --forget %s' if you trust the new key: %w", c.name, c.opts.Pin, c.name, err)
		}
		return err
	}
	c.connMu.Lock()
	defer c.connMu.Unlock()
	return c.establish(ctx, conn)
}

func (c *Client) establish(ctx context.Context, conn transport.Conn) error {
	c.mu.Lock()
	token, closed := c.token, c.err
	c.mu.Unlock()
	if closed != nil {
		_ = conn.CloseWithError(session.CodeOK, "")
		return closed
	}
	caps := uint64(session.CapOutputAcks | session.CapImageDeflate)
	if c.opts.StateSync {
		caps |= session.CapStateSync
	}
	if c.opts.LinkResume || c.opts.MayLink {
		caps |= linkresume.Cap
	}
	if c.opts.HostAttach {
		caps |= trplink.CapHostAttach
	}
	hcfg := &session.ClientConfig{Signers: c.signers, Token: c.opts.Token, ResumeToken: token, Panes: c.panes(), Build: c.opts.Build, Caps: caps, Pin: c.opts.Pin}
	if c.opts.RelayKey != nil {
		hcfg.RelayKey = relay.NodeOf(c.opts.RelayKey)
		hcfg.Caps |= session.CapReach
	}
	cs, err := handshake(ctx, conn, hcfg)
	if err != nil {
		_ = conn.CloseWithError(session.CodeOK, "")
		var tre *session.TokenRefusedError
		if errors.As(err, &tre) {
			return errfmt.Errorf("the server at %s refused the agent token: %s. It may have expired or been revoked: ask for a new one (tuios server token create on the server)", c.name, tre.Reason)
		}
		if pe := closeReason(err); pe != nil {
			return pe
		}
		if errors.Is(err, session.ErrRefused) {
			return errfmt.Errorf("the server at %s did not take any of your SSH keys. Add your public key to ~/.ssh/authorized_keys on the server: %w", c.name, err)
		}
		return err
	}
	lostSession := token != nil && !cs.Resumed
	if lostSession && c.link.Load() {
		_ = conn.CloseWithError(session.CodeOK, "")
		return ErrSessionLost
	}
	c.mu.Lock()
	if err := c.err; err != nil {
		c.mu.Unlock()
		_ = conn.CloseWithError(session.CodeOK, "")
		return err
	}
	ctl := newControl(cs, c.interval)
	old := c.conn
	c.conn, c.ctl, c.token, c.sid, c.caps, c.node = conn, ctl, cs.ResumeToken, cs.ID, cs.Caps, cs.Node
	if !cs.Node.IsZero() {
		c.relays, c.ticket = cs.Relays, cs.RelayTicket
		c.learnRelays(cs.Node, cs.Relays, cs.RelayTicket)
	}
	setRest(ctl, c.rest)
	select {
	case <-c.up:
	default:
		close(c.up)
	}
	c.linkActivity.Add(1)
	c.lostAt = time.Time{}
	c.mu.Unlock()
	if old != nil && old != conn {
		c.moves.Add(1)
		_ = old.CloseWithError(session.CodeOK, "the session moved to a new connection")
		c.failPending()
	}
	how := "new session"
	if cs.Resumed {
		how = "resumed the session"
	}
	c.opts.Logf("trp: connected to %s over %s%s, %s", c.name, conn.Kind(), c.pathText(conn), how)
	c.tellPath()
	if c.prefersQUIC(conn) {
		go c.upgrade(conn)
	}
	go c.readControl(ctl)
	if c.hasRelays() {
		go c.improve(conn, ctl, cs.Caps&session.CapReach != 0, old)
	}
	go c.acceptStreams(conn)
	if cs.Caps&session.CapStateSync != 0 {
		go c.readDatagrams(conn)
	}
	c.pmu.Lock()
	bridges := make([]*bridge, 0, len(c.bridges))
	for _, b := range c.bridges {
		bridges = append(bridges, b)
	}
	c.pmu.Unlock()
	for _, b := range bridges {
		if lostSession {
			b.end(errors.New("the server no longer holds the session"))
			continue
		}
		b.connected(conn)
	}
	return nil
}

func (c *Client) prefersQUIC(conn transport.Conn) bool {
	return (c.opts.PreferQUIC || c.opts.MayLink && c.link.Load()) && conn.Kind() == transport.KindTCP && !c.dialer.NoQUIC
}

// BecomeLink makes a client with MayLink work as one with LinkResume and
// PreferQUIC from now on, on the connection that it has. A device learns that
// its key may open host link streams only when the server refuses it another
// stream, and needs no second connection then.
func (c *Client) BecomeLink() {
	c.connMu.Lock()
	defer c.connMu.Unlock()
	if !c.opts.MayLink || c.link.Swap(true) {
		return
	}
	c.mu.Lock()
	conn := c.conn
	c.mu.Unlock()
	if c.prefersQUIC(conn) {
		go c.upgrade(conn)
	}
}

func (c *Client) stateSyncOn() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.caps&session.CapStateSync != 0
}

func (c *Client) supervise() {
	cut := testknob.String("trp_cut")
	for {
		c.mu.Lock()
		conn, ctl := c.conn, c.ctl
		c.mu.Unlock()
		why := c.waitLost(conn, ctl, cut)
		if c.ctx.Err() != nil {
			return
		}
		c.mu.Lock()
		moved := c.conn != conn
		c.mu.Unlock()
		if moved {
			continue
		}
		if pe := lostReason(conn, why); pe != nil {
			_ = conn.CloseWithError(session.CodeOK, "")
			c.fail(pe)
			return
		}
		if c.opts.Once || c.link.Load() && !c.linkResume() {
			_ = conn.CloseWithError(session.CodeOK, "")
			if why == nil {
				why = errors.New("the server closed the connection")
			}
			c.fail(errfmt.Errorf("lost the TRP connection to %s: %w", c.name, why))
			return
		}
		c.mu.Lock()
		c.up = make(chan struct{})
		c.lostAt = time.Now()
		if c.down != nil {
			close(c.down)
			c.down = nil
		}
		c.mu.Unlock()
		_ = conn.CloseWithError(session.CodeOK, "")
		c.failPending()
		c.lostInput()
		c.opts.Logf("trp: lost the connection to %s: %v", c.name, why)
		c.holdOff()
		for try := 0; ; try++ {
			if c.ctx.Err() != nil {
				return
			}
			err := c.connect(c.ctx)
			if err == nil {
				c.resumedNotice()
				break
			}
			if _, refused := errors.AsType[*trplink.PeerError](err); refused || errors.Is(err, transport.ErrPinMismatch) || errors.Is(err, session.ErrRefused) || errors.Is(err, ErrSessionLost) {
				c.fail(err)
				return
			}
			wait := min(time.Duration(50<<min(try, 6))*time.Millisecond, 2*time.Second)
			if c.link.Load() && c.Down() > slowRetryAfter {
				wait = slowRetry
			}
			wait += time.Duration(rand.Int64N(int64(wait / 4)))
			c.waitRetry(wait)
		}
	}
}

const (
	slowRetryAfter = 90 * time.Second
	slowRetry      = 10 * time.Second
	upgradeFirst   = 10 * time.Second
	upgradeMax     = 5 * time.Minute
	upgradeDial    = 10 * time.Second
)

// Down is how long the client has had no connection, or zero while it has
// one.
func (c *Client) Down() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.lostAt.IsZero() {
		return 0
	}
	return time.Since(c.lostAt)
}

// Rest makes the pings slow while nobody looks at the program. A lost server
// shows after two beats of session.HeartbeatInterval then.
func (c *Client) Rest(on bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rest = on
	if c.ctl != nil {
		setRest(c.ctl, on)
	}
}

func setRest(ctl any, on bool) {
	if r, ok := ctl.(interface{ Rest(on bool) }); ok {
		r.Rest(on)
	}
}

// Reconnect drops the connection now, so the client connects again and
// resumes the session. A heartbeat that got no answer calls it. It does
// nothing while the client has no connection.
func (c *Client) Reconnect() {
	c.mu.Lock()
	conn, up := c.conn, c.up
	c.mu.Unlock()
	select {
	case <-up:
	default:
		return
	}
	if conn != nil {
		_ = conn.CloseWithError(session.CodeOK, "the client connects again")
	}
}

// Moves counts the times the session moved to a new connection while the
// old one still worked, as from TCP to QUIC.
func (c *Client) Moves() uint64 { return c.moves.Load() }

func (c *Client) upgrade(tcp transport.Conn) {
	gap := upgradeFirst
	if c.opts.UpgradeAfter > 0 {
		gap = c.opts.UpgradeAfter
	}
	for {
		t := time.NewTimer(gap)
		select {
		case <-c.ctx.Done():
			t.Stop()
			return
		case <-tcp.Context().Done():
			t.Stop()
			return
		case <-t.C:
		}
		if c.moveToQUIC(tcp) {
			return
		}
		gap = min(gap*2, upgradeMax)
	}
}

func (c *Client) moveToQUIC(tcp transport.Conn) bool {
	ctx, cancel := context.WithTimeout(c.ctx, upgradeDial)
	defer cancel()
	qc, err := c.open(ctx, true)
	if err != nil {
		return false
	}
	return c.moved(ctx, tcp, qc, "trp: moved the session to %s from TCP to QUIC")
}

func (c *Client) moved(ctx context.Context, from, to transport.Conn, said string) bool {
	switch err := c.move(ctx, from, to); {
	case errors.Is(err, errMoved), errors.Is(err, ErrSessionLost):
		return true
	case err != nil:
		return false
	}
	c.opts.Logf(said, c.name)
	return true
}

var errMoved = errors.New("the session has another connection by now")

func (c *Client) move(ctx context.Context, from, to transport.Conn) error {
	c.connMu.Lock()
	defer c.connMu.Unlock()
	c.mu.Lock()
	same := c.conn == from
	c.mu.Unlock()
	if !same || from.Context().Err() != nil {
		_ = to.CloseWithError(session.CodeOK, "")
		return errMoved
	}
	err := c.establish(ctx, to)
	if errors.Is(err, ErrSessionLost) {
		c.fail(err)
	}
	return err
}

// MoveTo moves the session to conn, another connection to the same server,
// while the one it has still works. The link streams go on. When it fails,
// conn is closed and the session stays where it is.
func (c *Client) MoveTo(ctx context.Context, conn transport.Conn) error {
	c.mu.Lock()
	from := c.conn
	c.mu.Unlock()
	return c.move(ctx, from, conn)
}

// Done is closed when the client ended: after Close, or when it gave up.
func (c *Client) Done() <-chan struct{} { return c.ctx.Done() }

func (c *Client) failLinks(err error) {
	c.pmu.Lock()
	links := make([]*linkresume.Conn, 0, len(c.links))
	for rc := range c.links {
		links = append(links, rc)
	}
	c.pmu.Unlock()
	for _, rc := range links {
		rc.Fail(err)
	}
}

func (c *Client) holdOff() {
	hold := testknob.String("trp_hold")
	if hold == "" {
		return
	}
	for {
		if _, err := os.Stat(hold); err != nil {
			return
		}
		select {
		case <-c.ctx.Done():
			return
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func (c *Client) waitLost(conn transport.Conn, ctl *control, cut string) error {
	var silence <-chan struct{}
	_, relayed := conn.RemoteAddr().(reach.NodeAddr)
	if s, ok := conn.(transport.Silent); ok && !c.opts.Once && !relayed {
		silence = s.Silence()
	}
	var tick <-chan time.Time
	if cut != "" {
		t := time.NewTicker(50 * time.Millisecond)
		defer t.Stop()
		tick = t.C
	}
	for {
		select {
		case <-c.ctx.Done():
			return c.ctx.Err()
		case <-ctl.Done():
			return ctl.Err()
		case <-conn.Context().Done():
			return causeOf(conn)
		case <-silence:
			if c.moveSilent(conn) {
				return nil
			}
			return session.ErrPeerSilent
		case <-tick:
			if _, err := os.Stat(cut); err == nil {
				_ = os.Remove(cut)
				_ = conn.CloseWithError(session.CodeOK, "")
				return errors.New("cut on purpose by the trp_cut test knob")
			}
		}
	}
}

func (c *Client) fail(err error) {
	c.mu.Lock()
	c.err = err
	c.mu.Unlock()
	c.opts.Logf("trp: gave up on %s: %v", c.name, err)
	c.cancel()
	go c.closePaths(true)
	c.failPending()
	c.pmu.Lock()
	bridges := make([]*bridge, 0, len(c.bridges))
	for _, b := range c.bridges {
		bridges = append(bridges, b)
	}
	c.pmu.Unlock()
	for _, b := range bridges {
		b.end(err)
	}
	c.failLinks(err)
}

func (c *Client) failPending() {
	c.pmu.Lock()
	defer c.pmu.Unlock()
	for id, ch := range c.pending {
		close(ch)
		delete(c.pending, id)
	}
}

func (c *Client) readControl(ctl *control) {
	for {
		f, err := ctl.Recv(c.ctx)
		if err != nil {
			return
		}
		c.linkActivity.Add(1)
		if f.Type == frame.TypePaths {
			c.mu.Lock()
			m := c.reach.meet
			c.mu.Unlock()
			if m != nil {
				_ = answerPaths(m, f.Body)
			}
			continue
		}
		if f.Type != frame.TypeVerbResult {
			continue
		}
		var r msg.VerbResult
		if err := r.Unmarshal(f.Body); err != nil {
			continue
		}
		c.pmu.Lock()
		ch := c.pending[r.ID]
		delete(c.pending, r.ID)
		c.pmu.Unlock()
		if ch != nil {
			ch <- &r
		}
	}
}

func (c *Client) acceptStreams(conn transport.Conn) {
	for {
		open, st, err := acceptStream(c.ctx, conn)
		if err != nil {
			return
		}
		switch frame.Family(open.Family) {
		case frame.FamilyPaneOutput:
			c.pmu.Lock()
			owner := c.bridges[open.Transfer]
			c.pmu.Unlock()
			if owner == nil {
				st.Abort(session.CodeNotAllowed)
				continue
			}
			go owner.readPane(st)
		case frame.FamilyPaneState:
			go c.readStates(st)
		case frame.FamilyGraphics:
			go c.readImage(st)
		case frame.FamilyEvents, frame.FamilyTransfer:
			c.pmu.Lock()
			ch := c.incoming[open.Transfer]
			delete(c.incoming, open.Transfer)
			c.pmu.Unlock()
			if ch == nil {
				st.Abort(session.CodeNotAllowed)
				continue
			}
			ch <- st
		default:
			st.Abort(session.CodeNotAllowed)
		}
	}
}

func (c *Client) waitUp(ctx context.Context) (transport.Conn, *control, error) {
	for {
		c.mu.Lock()
		up, conn, ctl, err := c.up, c.conn, c.ctl, c.err
		c.mu.Unlock()
		if err != nil {
			return nil, nil, err
		}
		select {
		case <-up:
			return conn, ctl, nil
		default:
		}
		select {
		case <-up:
		case <-ctx.Done():
			return nil, nil, errfmt.Errorf("no TRP connection to %s: %w", c.name, ctx.Err())
		case <-c.ctx.Done():
		}
	}
}

// CallWithTimeout sends one JSON verb and waits for its result. A verb that
// fails returns a *session.VerbCallError with the code, message and hint of
// the daemon, as on the local socket.
func (c *Client) CallWithTimeout(verb string, params any, timeout time.Duration) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return c.call(ctx, verb, params, 0)
}

// Call is CallWithTimeout with a wait of 30 seconds.
func (c *Client) Call(verb string, params any) (json.RawMessage, error) {
	return c.CallWithTimeout(verb, params, 30*time.Second)
}

func (c *Client) call(ctx context.Context, verb string, params any, id uint64) (json.RawMessage, error) {
	var raw []byte
	switch p := params.(type) {
	case nil:
	case json.RawMessage:
		raw = p
	case []byte:
		raw = p
	default:
		b, err := jsonx.Marshal(p)
		if err != nil {
			return nil, err
		}
		raw = b
	}
	_, ctl, err := c.waitUp(ctx)
	if err != nil {
		return nil, err
	}
	if id == 0 {
		id = c.nextID.Add(1)
	}
	ch := make(chan *msg.VerbResult, 1)
	c.pmu.Lock()
	c.pending[id] = ch
	c.pmu.Unlock()
	v := msg.Verb{ID: id, Name: verb, Params: raw}
	if err := ctl.Send(frame.TypeVerb, v.AppendProto(nil)); err != nil {
		c.pmu.Lock()
		delete(c.pending, id)
		c.pmu.Unlock()
		return nil, err
	}
	select {
	case r, ok := <-ch:
		if !ok {
			return nil, c.lostOrClosed()
		}
		return verbAnswer(r)
	case <-ctx.Done():
		c.pmu.Lock()
		delete(c.pending, id)
		c.pmu.Unlock()
		return nil, errfmt.Errorf("%s did not answer in time over TRP: %w", verb, ctx.Err())
	}
}

func (c *Client) lostOrClosed() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if errors.Is(c.err, ErrClosed) {
		return ErrClosed
	}
	if pe, ok := errors.AsType[*trplink.PeerError](c.err); ok {
		return pe
	}
	return ErrLost
}

func verbAnswer(r *msg.VerbResult) (json.RawMessage, error) {
	if r.Error == "" {
		return json.RawMessage(r.Result), nil
	}
	e := &tuiosession.VerbCallError{Message: r.Error}
	if len(r.Result) > 0 {
		var full struct {
			Code    string                `json:"code"`
			Message string                `json:"message"`
			Hint    *tuiosession.VerbHint `json:"hint"`
		}
		if jsonx.Unmarshal(r.Result, &full) == nil {
			e.Code, e.Hint = full.Code, full.Hint
			if full.Message != "" {
				e.Message = full.Message
			}
		}
	}
	e.Code, e.Message = invisible.OneLine(e.Code), invisible.OneLine(e.Message)
	cleanHint(e.Hint)
	return nil, e
}

func (c *Client) expect(id uint64) chan transport.Stream {
	ch := make(chan transport.Stream, 1)
	c.pmu.Lock()
	c.incoming[id] = ch
	c.pmu.Unlock()
	return ch
}

func (c *Client) unexpect(id uint64) {
	c.pmu.Lock()
	delete(c.incoming, id)
	c.pmu.Unlock()
}

// Events is one subscription. It ends with the connection: subscribe again
// with after_seq to go on after a lost connection.
type Events struct {
	st transport.Stream
	r  *frame.Reader
	// Result is the answer of the subscribe verb.
	Result json.RawMessage
}

// Subscribe runs the subscribe verb with params and returns its events.
func (c *Client) Subscribe(params any) (*Events, error) {
	id := c.nextID.Add(1)
	ch := c.expect(id)
	ctx, cancel := context.WithTimeout(c.ctx, 30*time.Second)
	defer cancel()
	res, err := c.call(ctx, "subscribe", params, id)
	if err != nil {
		c.unexpect(id)
		return nil, err
	}
	select {
	case st := <-ch:
		return &Events{st: st, r: frame.NewReader(st), Result: res}, nil
	case <-ctx.Done():
		c.unexpect(id)
		return nil, errors.New("the server did not open the events stream")
	}
}

// Next returns the next event, as the JSON object the subscribe verb sends.
func (e *Events) Next() ([]byte, error) {
	for {
		f, err := e.r.Next()
		if err != nil {
			return nil, err
		}
		if f.Type != frame.TypeEvent {
			continue
		}
		var ev msg.Event
		if err := ev.Unmarshal(f.Body); err != nil {
			return nil, err
		}
		return ev.JSON, nil
	}
}

// Close ends the subscription.
func (e *Events) Close() error {
	e.st.Abort(session.CodeOK)
	return nil
}
