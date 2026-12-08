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
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	tuiosession "github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/testknob"
)

// Options sets up a Client.
type Options struct {
	// Addr is the server, as host:port.
	Addr string
	// Pin is the pin of the server key. The client refuses a server with
	// another key.
	Pin transport.Pin
	// Signers are the SSH keys to prove. Nil means the keys of ssh-agent and
	// of ~/.ssh.
	Signers []ssh.Signer
	// Build names the client in its Hello, such as its tuios version.
	Build string
	// Logf, when set, gets one line for each lost and each new connection.
	Logf func(format string, args ...any)
	// Node is the node id of the server. It is needed with Relays, and it
	// names the server when Addr is empty.
	Node transport.NodeID
	// Relays are the relays to reach the server through. With Addr too, the
	// client tries both, and the first path that connects wins.
	Relays []reach.Relay
	// RelayKey is the node key of the client on a relay. The server gives a
	// ticket for it in Welcome. It is needed with Relays.
	RelayKey ed25519.PrivateKey
	// Ticket is a relay ticket that the server signed for RelayKey.
	Ticket []byte
	// OnConnect, when set, gets the status line after each new connection.
	OnConnect func(status string)
}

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
	paths  *reach.PathConn
	pt     *transport.PacketTransport

	mu     sync.Mutex
	conn   transport.Conn
	ctl    *session.Control
	up     chan struct{}
	token  []byte
	sid    session.SessionID
	node   transport.NodeID
	relays []string
	ticket []byte
	err    error

	nextID   atomic.Uint64
	pmu      sync.Mutex
	pending  map[uint64]chan *msg.VerbResult
	incoming map[uint64]chan transport.Stream
	bridges  map[uint64]*bridge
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
	}
	c := &Client{
		opts:     opts,
		dialer:   &transport.Dialer{Pin: opts.Pin},
		interval: testknob.Millis("trp_beat"),
		up:       make(chan struct{}),
		pending:  map[uint64]chan *msg.VerbResult{},
		incoming: map[uint64]chan transport.Stream{},
		bridges:  map[uint64]*bridge{},
		cleanup:  func() {},
	}
	c.name = opts.Addr
	if c.name == "" {
		c.name = opts.Node.String()
	}
	if len(opts.Relays) > 0 {
		if err := c.openPaths(); err != nil {
			return nil, err
		}
	}
	c.signers = opts.Signers
	if c.signers == nil {
		s, cleanup, err := session.LoadSigners()
		if err != nil {
			c.closePaths()
			return nil, err
		}
		c.signers, c.cleanup = s, cleanup
	}
	c.ctx, c.cancel = context.WithCancel(context.Background())
	if err := c.connect(ctx); err != nil {
		c.cancel()
		c.cleanup()
		c.closePaths()
		return nil, err
	}
	go c.supervise()
	return c, nil
}

// Close ends the session.
func (c *Client) Close() error {
	c.mu.Lock()
	conn := c.conn
	if c.err == nil {
		c.err = ErrClosed
	}
	c.mu.Unlock()
	c.cancel()
	c.pmu.Lock()
	bridges := make([]*bridge, 0, len(c.bridges))
	for _, b := range c.bridges {
		bridges = append(bridges, b)
	}
	c.pmu.Unlock()
	for _, b := range bridges {
		b.end(ErrClosed)
	}
	if conn != nil {
		_ = conn.CloseWithError(session.CodeOK, "")
	}
	c.cleanup()
	c.closePaths()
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

func (c *Client) connect(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	conn, err := c.dial(ctx)
	if err != nil {
		if errors.Is(err, transport.ErrPinMismatch) {
			return errfmt.Errorf("the key of the server at %s does not match the pin %s. Someone may be in the path, or the server has a new key. Check the server with 'tuios server pin' and run 'tuios connect --forget %s' if you trust the new key: %w", c.name, c.opts.Pin, c.name, err)
		}
		return err
	}
	c.mu.Lock()
	token := c.token
	c.mu.Unlock()
	hcfg := &session.ClientConfig{Signers: c.signers, ResumeToken: token, Panes: c.panes(), Build: c.opts.Build, Pin: c.opts.Pin}
	if c.opts.RelayKey != nil {
		hcfg.RelayKey = relay.NodeOf(c.opts.RelayKey)
	}
	cs, err := session.Handshake(ctx, conn, hcfg)
	if err != nil {
		_ = conn.CloseWithError(session.CodeOK, "")
		if errors.Is(err, session.ErrRefused) {
			return errfmt.Errorf("the server at %s did not take any of your SSH keys. Add your public key to ~/.ssh/authorized_keys on the server: %w", c.name, err)
		}
		return err
	}
	ctl := session.ClientControl(cs, c.interval)
	c.mu.Lock()
	lostSession := token != nil && !cs.Resumed
	c.conn, c.ctl, c.token, c.sid, c.node = conn, ctl, cs.ResumeToken, cs.ID, cs.Node
	if !cs.Node.IsZero() {
		c.relays, c.ticket = cs.Relays, cs.RelayTicket
	}
	close(c.up)
	c.mu.Unlock()
	if c.paths != nil && len(cs.RelayTicket) > 0 {
		_ = c.paths.AddTicket(cs.RelayTicket)
	}
	how := "new session"
	if cs.Resumed {
		how = "resumed the session"
	}
	c.opts.Logf("trp: connected to %s over %s%s, %s", c.name, conn.Kind(), c.pathText(conn), how)
	if c.opts.OnConnect != nil {
		c.opts.OnConnect(c.Status().Text)
	}
	go c.readControl(ctl)
	go c.acceptStreams(conn)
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
		c.up = make(chan struct{})
		c.mu.Unlock()
		_ = conn.CloseWithError(session.CodeOK, "")
		c.failPending()
		c.opts.Logf("trp: lost the connection to %s: %v", c.name, why)
		c.holdOff()
		for try := 0; ; try++ {
			if c.ctx.Err() != nil {
				return
			}
			err := c.connect(c.ctx)
			if err == nil {
				break
			}
			if errors.Is(err, transport.ErrPinMismatch) || errors.Is(err, session.ErrRefused) {
				c.fail(err)
				return
			}
			wait := min(time.Duration(50<<min(try, 6))*time.Millisecond, 2*time.Second)
			wait += time.Duration(rand.Int64N(int64(wait / 4)))
			select {
			case <-c.ctx.Done():
				return
			case <-time.After(wait):
			}
		}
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

func (c *Client) waitLost(conn transport.Conn, ctl *session.Control, cut string) error {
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
			return transport.Cause(conn)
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
}

func (c *Client) failPending() {
	c.pmu.Lock()
	defer c.pmu.Unlock()
	for id, ch := range c.pending {
		close(ch)
		delete(c.pending, id)
	}
}

func (c *Client) readControl(ctl *session.Control) {
	for {
		f, err := ctl.Recv(c.ctx)
		if err != nil {
			return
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
		open, st, err := session.AcceptStream(c.ctx, conn)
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

func (c *Client) waitUp(ctx context.Context) (transport.Conn, *session.Control, error) {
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
			return nil, ErrLost
		}
		return verbAnswer(r)
	case <-ctx.Done():
		c.pmu.Lock()
		delete(c.pending, id)
		c.pmu.Unlock()
		return nil, errfmt.Errorf("%s did not answer in time over TRP: %w", verb, ctx.Err())
	}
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
