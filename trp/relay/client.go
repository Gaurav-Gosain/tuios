package relay

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"strings"
	"sync"
	"time"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/transport"
)

// Client errors.
var (
	// ErrRefused means the relay closed the connection before Welcome: the
	// proof was not valid, or the relay refused the home.
	ErrRefused = errors.New("trp/relay: the relay refused the connection")
	// ErrRelayPin means the relay's TLS key does not match the pin.
	ErrRelayPin = errors.New("trp/relay: the relay key does not match the pin")
	// ErrClosed means the connection ended.
	ErrClosed = errors.New("trp/relay: the relay connection is closed")
)

// ClientConfig configures a connection to a relay.
type ClientConfig struct {
	// URL is the relay URL. The proof signs its normal form.
	URL string
	// Key is the node key of this peer.
	Key ed25519.PrivateKey
	// Home asks the relay to route packets for this node to this
	// connection.
	Home bool
	// Pin, when set, is the pin of the relay's TLS key, for a relay with a
	// self-signed key. Without it the relay key is checked with RootCAs or
	// the system roots.
	Pin     transport.Pin
	RootCAs *x509.CertPool
	// Build names the software, for the relay's log. At most 64 bytes.
	Build string
	// Dial opens the TCP connection. Nil uses a net.Dialer.
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)
}

// EventKind is the kind of an Event.
type EventKind int

// Event kinds.
const (
	EventPacket EventKind = iota + 1
	EventPeerGone
	EventHealth
	EventRestarting
	EventClose
)

// Event is one thing the relay sent: a packet, a peer it cannot reach, a
// health line, a restart notice or a Close.
type Event struct {
	Kind       EventKind
	Peer       transport.NodeID
	Packet     []byte
	Reason     GoneReason
	Text       string
	Restarting Restarting
	Close      Close
}

// Client is one connection to a relay.
type Client struct {
	nc      net.Conn
	node    transport.NodeID
	welcome Welcome
	events  chan Event

	wmu sync.Mutex
	w   *frame.Writer

	done chan struct{}
	once sync.Once
	mu   sync.Mutex
	err  error
}

type upgraded struct {
	nc      net.Conn
	r       *frame.Reader
	url     string
	binding []byte
}

func upgrade(ctx context.Context, cfg ClientConfig) (*upgraded, error) {
	norm, err := NormalizeURL(cfg.URL)
	if err != nil {
		return nil, err
	}
	u, _ := url.Parse(norm)
	dial := cfg.Dial
	if dial == nil {
		var d net.Dialer
		dial = d.DialContext
	}
	raw, err := dial(ctx, "tcp", u.Host)
	if err != nil {
		return nil, err
	}
	tc := &tls.Config{
		ServerName: u.Hostname(),
		NextProtos: []string{"http/1.1"},
		MinVersion: tls.VersionTLS13,
		RootCAs:    cfg.RootCAs,
	}
	if !cfg.Pin.IsZero() {
		pin := cfg.Pin
		tc.InsecureSkipVerify = true //nolint:gosec // the relay key is pinned in VerifyConnection
		tc.VerifyConnection = func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return ErrRelayPin
			}
			got := transport.PinOf(cs.PeerCertificates[0].RawSubjectPublicKeyInfo)
			if subtle.ConstantTimeCompare(got[:], pin[:]) != 1 {
				return ErrRelayPin
			}
			return nil
		}
	}
	nc := tls.Client(raw, tc)
	if dl, ok := ctx.Deadline(); ok {
		_ = nc.SetDeadline(dl)
	}
	stop := context.AfterFunc(ctx, func() { _ = nc.SetDeadline(time.Unix(1, 0)) })
	defer stop()
	fail := func(err error) (*upgraded, error) {
		_ = nc.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	if err := nc.HandshakeContext(ctx); err != nil {
		return fail(err)
	}
	req := "GET " + u.EscapedPath() + " HTTP/1.1\r\nHost: " + u.Host + "\r\nConnection: Upgrade\r\nUpgrade: " + UpgradeProto + "\r\n\r\n"
	if _, err := io.WriteString(nc, req); err != nil {
		return fail(err)
	}
	br := bufio.NewReader(nc)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodGet})
	if err != nil {
		return fail(err)
	}
	if resp.StatusCode != http.StatusSwitchingProtocols || !headerHas(textproto.MIMEHeader(resp.Header), "Upgrade", UpgradeProto) {
		_ = resp.Body.Close()
		return fail(errors.New("trp/relay: the relay did not upgrade: " + resp.Status))
	}
	r := frame.NewReader(br)
	r.SetMaxSize(MaxFrame)
	up := &upgraded{nc: nc, r: r, url: norm}
	if strings.EqualFold(resp.Header.Get(AuthHeader), "challenge") {
		f, err := r.Next()
		if err != nil {
			return fail(err)
		}
		data, err := decodePing(f.Body)
		if err != nil || f.Type != TypePing || len(data) != BindingLen {
			return fail(ErrMalformed)
		}
		up.binding = append([]byte(nil), data...)
	} else {
		cs := nc.ConnectionState()
		ekm, err := cs.ExportKeyingMaterial(ExporterLabel, nil, BindingLen)
		if err != nil {
			return fail(err)
		}
		up.binding = ekm
	}
	return up, nil
}

// Dial connects to a relay, proves the node key and waits for Welcome.
func Dial(ctx context.Context, cfg ClientConfig) (*Client, error) {
	if len(cfg.Key) != ed25519.PrivateKeySize {
		return nil, errors.New("trp/relay: the node key is not an ed25519 private key")
	}
	if len(cfg.Build) > maxBuild {
		cfg.Build = cfg.Build[:maxBuild]
	}
	up, err := upgrade(ctx, cfg)
	if err != nil {
		return nil, err
	}
	h := Hello{Node: NodeOf(cfg.Key), Home: cfg.Home, Build: cfg.Build}
	h.Sig = SignProof(cfg.Key, up.url, up.binding)
	c := &Client{
		nc:     up.nc,
		node:   h.Node,
		w:      frame.NewWriter(up.nc),
		events: make(chan Event, 256),
		done:   make(chan struct{}),
	}
	stop := context.AfterFunc(ctx, func() { _ = up.nc.SetDeadline(time.Unix(1, 0)) })
	fail := func(err error) (*Client, error) {
		stop()
		_ = up.nc.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	if err := c.w.WriteFrame(TypeHello, h.Append(nil)); err != nil {
		return fail(err)
	}
	f, err := up.r.Next()
	if err != nil {
		return fail(ErrRefused)
	}
	switch f.Type {
	case TypeWelcome:
	case TypeClose:
		var cl Close
		if cl.Decode(f.Body) == nil && cl.Reason != "" {
			return fail(errors.New("trp/relay: the relay refused the connection: " + cl.Reason))
		}
		return fail(ErrRefused)
	default:
		return fail(ErrMalformed)
	}
	if err := c.welcome.Decode(f.Body); err != nil {
		return fail(err)
	}
	if !stop() {
		return fail(ctx.Err())
	}
	_ = up.nc.SetDeadline(time.Time{})
	go c.readLoop(up.r)
	go c.keepalive()
	return c, nil
}

// Node is the node id this connection proved.
func (c *Client) Node() transport.NodeID { return c.node }

// Welcome is the relay's Welcome.
func (c *Client) Welcome() Welcome { return c.welcome }

// Events delivers what the relay sends. It is closed when the connection
// ends; Err then says why. A packet that finds the channel full is dropped,
// as UDP drops it.
func (c *Client) Events() <-chan Event { return c.events }

// Done is closed when the connection ends.
func (c *Client) Done() <-chan struct{} { return c.done }

// Err is the reason the connection ended, or nil while it runs.
func (c *Client) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

func (c *Client) write(t frame.Type, body []byte) error {
	select {
	case <-c.done:
		return ErrClosed
	default:
	}
	c.wmu.Lock()
	defer c.wmu.Unlock()
	_ = c.nc.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if err := c.w.WriteFrame(t, body); err != nil {
		c.end(err)
		return err
	}
	return nil
}

// SendTicket gives the relay a ticket. Send it before the first Send to its
// issuer. The relay answers a refused ticket with PeerGone.
func (c *Client) SendTicket(ticket []byte) error {
	if len(ticket) != TicketLen {
		return ErrTicketMalformed
	}
	return c.write(TypeTicket, appendTicket(nil, ticket))
}

// Send sends one packet to dst.
func (c *Client) Send(dst transport.NodeID, packet []byte) error {
	if len(packet) > MaxPacket {
		return errors.New("trp/relay: the packet is too large")
	}
	return c.write(TypeSend, (&Packet{Peer: dst, Packet: packet}).Append(nil))
}

// Close sends Close and ends the connection.
func (c *Client) Close() error {
	_ = c.write(TypeClose, (&Close{Code: CloseNormal}).Append(nil))
	c.end(ErrClosed)
	return nil
}

func (c *Client) end(err error) {
	c.once.Do(func() {
		c.mu.Lock()
		c.err = err
		c.mu.Unlock()
		close(c.done)
		_ = c.nc.Close()
	})
}

func (c *Client) keepalive() {
	every := time.Duration(c.welcome.KeepaliveMS) * time.Millisecond
	if every <= 0 || every > time.Minute {
		every = 30 * time.Second
	}
	t := time.NewTicker(every)
	defer t.Stop()
	var d [8]byte
	_, _ = rand.Read(d[:])
	for {
		select {
		case <-c.done:
			return
		case <-t.C:
			d[0]++
			if c.write(TypePing, appendPing(nil, d[:])) != nil {
				return
			}
		}
	}
}

func (c *Client) deliver(ev Event, mayDrop bool) {
	if mayDrop {
		select {
		case c.events <- ev:
		default:
		}
		return
	}
	select {
	case c.events <- ev:
	case <-c.done:
	}
}

func (c *Client) readLoop(r *frame.Reader) {
	defer close(c.events)
	every := time.Duration(c.welcome.KeepaliveMS) * time.Millisecond
	if every <= 0 || every > time.Minute {
		every = 30 * time.Second
	}
	for {
		_ = c.nc.SetReadDeadline(time.Now().Add(2 * every))
		f, err := r.Next()
		if err != nil {
			c.end(err)
			return
		}
		switch f.Type {
		case TypeRecv:
			var p Packet
			if p.Decode(f.Body) != nil {
				c.end(ErrMalformed)
				return
			}
			c.deliver(Event{Kind: EventPacket, Peer: p.Peer, Packet: append([]byte(nil), p.Packet...)}, true)
		case TypePeerGone:
			var g PeerGone
			if g.Decode(f.Body) != nil {
				c.end(ErrMalformed)
				return
			}
			c.deliver(Event{Kind: EventPeerGone, Peer: g.Node, Reason: g.Reason}, false)
		case TypePing:
			data, err := decodePing(f.Body)
			if err != nil {
				c.end(ErrMalformed)
				return
			}
			go func() { _ = c.write(TypePong, appendPing(nil, data)) }()
		case TypePong:
		case TypeHealth:
			text, err := decodeHealth(f.Body)
			if err != nil {
				c.end(ErrMalformed)
				return
			}
			c.deliver(Event{Kind: EventHealth, Text: text}, false)
		case TypeRestarting:
			var rs Restarting
			if rs.Decode(f.Body) != nil {
				c.end(ErrMalformed)
				return
			}
			c.deliver(Event{Kind: EventRestarting, Restarting: rs}, false)
		case TypeClose:
			var cl Close
			_ = cl.Decode(f.Body)
			c.deliver(Event{Kind: EventClose, Close: cl}, false)
			c.end(ErrClosed)
			return
		case TypeHello, TypeWelcome, TypeTicket, TypeSend:
			c.end(ErrMalformed)
			return
		}
	}
}
