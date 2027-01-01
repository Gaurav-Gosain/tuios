package dial

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"
	"tuios.dev/trp/session"
	"tuios.dev/trp/transport"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/trpclient"
)

const (
	trpDialWait  = 5 * time.Second
	trpHelloWait = 5 * time.Second
	trpBeat      = 2 * time.Second
)

// TRPConfig is how a device reaches a computer over tuios://.
type TRPConfig struct {
	// Addrs are the addresses of the computer's TRP server, as host:port.
	// The one that worked last goes first.
	Addrs []string
	// Tailnet is the tailnet inside the app, or nil.
	Tailnet Tailnet
	// Pin is the pin of the server key.
	Pin transport.Pin
	// Key signs in (LoadKey).
	Key ssh.Signer
	// Device is the name the device gives itself on the link. The name in
	// the key's forced command wins.
	Device string
	// ClientVersion is the app's version, for the computer's log.
	ClientVersion string
	// Log, when set, receives the link's log lines.
	Log func(format string, args ...any)
}

type trpWays struct {
	cfg  TRPConfig
	w    *way
	one  *transport.Dialer
	been atomic.Bool
}

func newTRPWays(cfg TRPConfig, addrs []string) *trpWays {
	return &trpWays{cfg: cfg, w: &way{tailnet: cfg.Tailnet, addrs: addrs}, one: &transport.Dialer{Pin: cfg.Pin}}
}

func (r *trpWays) race(ctx context.Context, ways []string, quic bool) (transport.Conn, string, error) {
	ctx, cancel := context.WithTimeout(ctx, trpDialWait)
	defer cancel()
	return Race(ctx, ways, Stagger, func(ctx context.Context, w string) (transport.Conn, error) {
		addr, in := Inside(w)
		d := r.one
		if in || quic || len(ways) > 1 {
			d = &transport.Dialer{Pin: r.cfg.Pin, NoTCP: quic}
		}
		if in {
			return r.cfg.Tailnet.DialTRP(ctx, d, addr)
		}
		return d.Dial(ctx, addr)
	}, func(c transport.Conn) { _ = c.CloseWithError(session.CodeOK, "") })
}

func (r *trpWays) dial(ctx context.Context, quic bool) (transport.Conn, error) {
	conn, used, err := r.race(ctx, r.w.order(), quic)
	if err == nil {
		r.been.Store(true)
		r.w.note(used, nil)
		return conn, nil
	}
	if quic {
		return nil, err
	}
	r.w.note("", err)
	if r.been.Load() && !allOf(err, transport.ErrPinMismatch) {
		return nil, errors.New(err.Error())
	}
	return nil, err
}

func allOf(err, target error) bool {
	many, ok := err.(interface{ Unwrap() []error })
	if !ok {
		return errors.Is(err, target)
	}
	for _, e := range many.Unwrap() {
		if !errors.Is(e, target) {
			return false
		}
	}
	return true
}

func (r *trpWays) client(ctx context.Context, link bool) (*trpclient.Client, error) {
	return trpclient.Dial(ctx, trpclient.Options{Addr: r.cfg.Addrs[0], Dial: r.dial, Pin: r.cfg.Pin, Signers: []ssh.Signer{r.cfg.Key}, Build: r.cfg.ClientVersion, LinkResume: link, MayLink: !link, PreferQUIC: link, Beat: trpBeat})
}

const (
	betterFirst = 3 * time.Second
	betterMax   = 5 * time.Minute
)

func (r *trpWays) better(c *trpclient.Client, kick <-chan struct{}, logf func(string, ...any)) {
	gap := betterFirst
	for {
		t := time.NewTimer(gap)
		select {
		case <-c.Done():
			t.Stop()
			return
		case <-kick:
			t.Stop()
			gap = betterFirst
			continue
		case <-t.C:
		}
		gap = min(gap*2, betterMax)
		direct := r.w.direct()
		if len(direct) == 0 || c.Down() > 0 {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*trpDialWait)
		conn, used, err := r.race(ctx, direct, true)
		if err == nil {
			if err = c.MoveTo(ctx, conn); err == nil {
				r.w.note(used, nil)
				logf("moved to %s without a break", used)
				gap = betterFirst
			}
		}
		cancel()
	}
}

// DirectTRP is a Transport of the person's own key, with the way it uses.
type DirectTRP struct {
	*trpclient.Client
	way *way
}

// Addr is the address of the last connection.
func (t *DirectTRP) Addr() string {
	addr, _, _ := t.way.last()
	return addr
}

// Inside reports whether the connection goes through the tailnet inside the
// app.
func (t *DirectTRP) Inside() bool {
	_, in, _ := t.way.last()
	return in
}

// HelloError says the TRP server took the connection, and the daemon behind
// it did not answer on it.
type HelloError struct{ Err error }

func (e *HelloError) Error() string { return e.Err.Error() }

// Unwrap returns the reason.
func (e *HelloError) Unwrap() error { return e.Err }

// DialTRP connects to a computer over tuios://, and says hello to its daemon
// before it returns. It gives the transport and the address that answered.
//
// The key decides the kind of the transport. A plain line in authorized_keys
// is the person's key, and its streams reach the daemon as the person's own.
// A paired key may open host link streams only, so its transport is a
// TRPLink, and the computer holds the device to its allow list as it does
// over SSH.
func DialTRP(ctx context.Context, cfg TRPConfig) (daemonclient.Transport, string, error) {
	if len(cfg.Addrs) == 0 {
		return nil, "", errors.New("no address to connect to")
	}
	r := newTRPWays(cfg, cfg.Addrs)
	c, err := r.client(ctx, false)
	if err != nil {
		return nil, "", err
	}
	addr, _, _ := r.w.last()
	err = sayHello(ctx, c, cfg.ClientVersion)
	if err == nil {
		return &DirectTRP{Client: c, way: r.w}, addr, nil
	}
	if refused, ok := errors.AsType[*trpclient.StreamRefusedError](err); !ok || !refused.Key() {
		_ = c.Close()
		return nil, addr, &HelloError{err}
	}
	c.BecomeLink()
	l, err := newTRPLink(cfg, r, c)
	if err != nil {
		_ = c.Close()
		return nil, addr, err
	}
	if err := l.answered(ctx); err != nil {
		_ = l.Close()
		return nil, addr, &HelloError{err}
	}
	return l, l.Addr(), nil
}

func (t *TRPLink) answered(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, trpHelloWait)
	defer cancel()
	if t.mgr.SettledReport(ctx, linkHostName).Up() {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	st := t.Status()
	return errors.New(st.Text + " " + st.Detail)
}

func sayHello(ctx context.Context, t daemonclient.Transport, version string) error {
	ctx, cancel := context.WithTimeout(ctx, trpHelloWait)
	defer cancel()
	conn, err := t.Open(ctx, daemonclient.OpenOptions{})
	if err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	vc, err := daemonclient.NewConn(conn, version)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}
	return vc.Close()
}

// TRPLink is a Transport over the tuios host link on a TRP connection: the
// link layer of SSHLink, with a stream of the TRP connection for each stream
// of the link.
type TRPLink struct {
	hostLink
	cur  atomic.Pointer[trpclient.Client]
	kick chan struct{}
	rest atomic.Bool
}

func newTRPLink(cfg TRPConfig, r *trpWays, first *trpclient.Client) (*TRPLink, error) {
	t := &TRPLink{kick: make(chan struct{}, 1)}
	var have atomic.Pointer[trpclient.Client]
	have.Store(first)
	logf := cfg.Log
	if logf == nil {
		logf = func(format string, args ...any) { log.Printf("link: "+format, args...) }
	}
	l, err := startLink(federation.Host{Addr: r.w.order()[0], Transport: federation.TransportTRP}, r.w, federation.Options{
		DialStreams: func(ctx context.Context, _ federation.Host) (federation.StreamLink, error) {
			c := have.Swap(nil)
			if c == nil {
				var err error
				if c, err = r.client(ctx, true); err != nil {
					return nil, err
				}
			}
			t.cur.Store(c)
			go r.better(c, t.kick, logf)
			c.Rest(t.rest.Load())
			return c.Link(), nil
		},
		ClientVersion: cfg.ClientVersion,
		Self:          cfg.Device,
		Log:           logf,
	})
	if err != nil {
		return nil, err
	}
	t.hostLink = l
	return t, nil
}

// Open opens a stream of the link to the computer's daemon.
func (t *TRPLink) Open(ctx context.Context, opts daemonclient.OpenOptions) (net.Conn, error) {
	return t.open(ctx, opts)
}

// Status reports the link's state. A link that lost its connection keeps its
// streams for the next one and is connecting until then.
func (t *TRPLink) Status() daemonclient.TransportStatus {
	st := t.status()
	c := t.cur.Load()
	switch {
	case c == nil || st.State != daemonclient.TransportUp:
	case c.Down() > 0:
		st.State, st.Text = daemonclient.TransportConnecting, "Connecting"
	default:
		if rtt := c.Status().RTTMillis; rtt > 0 {
			st.RTTMillis = rtt
		}
		st.Text = fmt.Sprintf("Connected over %s, tuios %s, %d ms", c.Kind(), st.DaemonVersion, st.RTTMillis)
	}
	return st
}

// Caps of a TRP link: the person's connections, over a network, that go on
// after a change of network.
func (t *TRPLink) Caps() daemonclient.Caps {
	return daemonclient.CapHuman | daemonclient.CapRemote | daemonclient.CapResume
}

// Retry makes the link connect again now, on the network the device has now.
// Its streams go on.
func (t *TRPLink) Retry() {
	if c := t.cur.Load(); c != nil {
		c.Reconnect()
	}
	select {
	case t.kick <- struct{}{}:
	default:
	}
	t.mgr.Retry(linkHostName)
}

// Rest makes the pings of the link slow while nobody looks at the app.
func (t *TRPLink) Rest(on bool) {
	t.rest.Store(on)
	if c := t.cur.Load(); c != nil {
		c.Rest(on)
	}
}

// Close ends the link and its streams.
func (t *TRPLink) Close() error { return t.stop() }
