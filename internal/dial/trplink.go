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

func (cfg *TRPConfig) dial(ctx context.Context, addrs []string, link bool) (*trpclient.Client, string, error) {
	ctx, cancel := context.WithTimeout(ctx, trpDialWait)
	defer cancel()
	return Race(ctx, addrs, Stagger, func(ctx context.Context, addr string) (*trpclient.Client, error) {
		return trpclient.Dial(ctx, trpclient.Options{Addr: addr, Pin: cfg.Pin, Signers: []ssh.Signer{cfg.Key}, Build: cfg.ClientVersion, LinkResume: link, PreferQUIC: link, Beat: trpBeat})
	}, func(c *trpclient.Client) { _ = c.Close() })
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
	c, addr, err := cfg.dial(ctx, cfg.Addrs, false)
	if err != nil {
		return nil, "", err
	}
	err = sayHello(ctx, c, cfg.ClientVersion)
	if err == nil {
		return c, addr, nil
	}
	_ = c.Close()
	if refused, ok := errors.AsType[*trpclient.StreamRefusedError](err); !ok || !refused.Key() {
		return nil, addr, &HelloError{err}
	}
	l, err := newTRPLink(cfg, First(addr, cfg.Addrs))
	if err != nil {
		return nil, addr, err
	}
	if err := sayHello(ctx, l, cfg.ClientVersion); err != nil {
		if st := l.Status(); st.State == daemonclient.TransportDown {
			err = errors.New(st.Text + " " + st.Detail)
		}
		_ = l.Close()
		return nil, addr, &HelloError{err}
	}
	return l, l.Addr(), nil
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
	cur atomic.Pointer[trpclient.Client]
}

func newTRPLink(cfg TRPConfig, addrs []string) (*TRPLink, error) {
	w := &way{addrs: addrs}
	t := &TRPLink{}
	logf := cfg.Log
	if logf == nil {
		logf = func(format string, args ...any) { log.Printf("link: "+format, args...) }
	}
	l, err := startLink(federation.Host{Addr: addrs[0], Transport: federation.TransportTRP}, w, federation.Options{
		DialStreams: func(ctx context.Context, _ federation.Host) (federation.StreamLink, error) {
			c, addr, err := cfg.dial(ctx, w.order(), true)
			w.note(addr, err)
			if err != nil {
				return nil, err
			}
			t.cur.Store(c)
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

// Addr is the address of the last connection, or "" when the last attempt
// failed.
func (t *TRPLink) Addr() string {
	addr, _ := t.way.last()
	return addr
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
	t.mgr.Retry(linkHostName)
}

// Close ends the link and its streams.
func (t *TRPLink) Close() error { return t.stop() }
