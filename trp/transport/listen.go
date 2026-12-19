package transport

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/quic-go/quic-go"
)

var tlsHandshakeTimeout = 3 * time.Second

// Listener accepts TRP connections on one port, over UDP for QUIC and over
// TCP for the fallback carrier.
type Listener struct {
	id *Identity

	udp *net.UDPConn
	qtr *quic.Transport
	ql  *quic.EarlyListener
	tl  net.Listener

	gate  *gate
	conns chan Conn
	done  chan struct{}
	once  sync.Once
	wg    sync.WaitGroup
}

// ListenOptions turns off one carrier, for tests and for servers behind a
// network that drops one of them, and sets the limits on connections that
// have not proved a key yet (see Admit).
type ListenOptions struct {
	NoQUIC bool
	NoTCP  bool
	// MaxPending caps the connections not admitted yet. Zero means
	// DefaultMaxPending. A connection over the cap is closed at once.
	MaxPending int
	// MaxPendingPerHost caps them per IP address, or per /56 for IPv6.
	// Zero means DefaultMaxPendingPerHost.
	MaxPendingPerHost int
}

// Listen serves the identity on addr. With port 0 it picks one port that is
// free for both UDP and TCP.
func Listen(addr string, id *Identity, opts ListenOptions) (*Listener, error) {
	if opts.NoQUIC && opts.NoTCP {
		return nil, errors.New("trp: a listener needs QUIC or TCP")
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	l := &Listener{id: id, gate: newGate(opts.MaxPending, opts.MaxPendingPerHost), conns: make(chan Conn, muxAcceptQueue), done: make(chan struct{})}
	tries := 1
	if port == "0" {
		tries = 20
	}
	for range tries {
		err = l.bind(host, port, opts)
		if err == nil {
			break
		}
	}
	if err != nil {
		return nil, err
	}
	if l.ql != nil {
		l.wg.Go(l.acceptQUIC)
	}
	if l.tl != nil {
		l.wg.Go(l.acceptTCP)
	}
	return l, nil
}

func (l *Listener) bind(host, port string, opts ListenOptions) error {
	var udp *net.UDPConn
	if !opts.NoQUIC {
		ua, err := net.ResolveUDPAddr("udp", net.JoinHostPort(host, port))
		if err != nil {
			return err
		}
		udp, err = net.ListenUDP("udp", ua)
		if err != nil {
			return err
		}
		port = strconv.Itoa(udp.LocalAddr().(*net.UDPAddr).Port)
	}
	var tl net.Listener
	if !opts.NoTCP {
		var err error
		tl, err = net.Listen("tcp", net.JoinHostPort(host, port))
		if err != nil {
			if udp != nil {
				_ = udp.Close()
			}
			return err
		}
	}
	if udp != nil {
		tr := &quic.Transport{Conn: udp, VerifySourceAddress: func(net.Addr) bool { return l.gate.busy() }}
		ql, err := tr.ListenEarly(l.id.serverTLS(), quicConfig())
		if err != nil {
			_ = tr.Close()
			if tl != nil {
				_ = tl.Close()
			}
			return err
		}
		l.udp, l.qtr, l.ql = udp, tr, ql
	}
	l.tl = tl
	return nil
}

// Addr is the address the listener serves. UDP and TCP share its port.
func (l *Listener) Addr() net.Addr {
	if l.tl != nil {
		return l.tl.Addr()
	}
	return l.udp.LocalAddr()
}

// Accept waits for the next connection on either carrier. A QUIC connection
// may come back before its handshake is complete, so it can carry 0-RTT
// data: see Conn.HandshakeComplete.
func (l *Listener) Accept(ctx context.Context) (Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-l.done:
		return nil, ErrClosed
	}
}

func (l *Listener) deliver(c Conn) {
	select {
	case l.conns <- c:
	case <-l.done:
		_ = c.CloseWithError(0, "server is closing")
	}
}

func (l *Listener) acceptQUIC() {
	for {
		c, err := l.ql.Accept(context.Background())
		if err != nil {
			return
		}
		t := l.gate.enter(c.RemoteAddr())
		if t == nil {
			_ = c.CloseWithError(0, "the server is busy")
			continue
		}
		t.releaseOnClose(c.Context())
		l.deliver(&quicConn{c: c, ticket: t, probe: newStallProbe(c)})
	}
}

func (l *Listener) acceptTCP() {
	cfg := l.id.serverTLS()
	for {
		nc, err := l.tl.Accept()
		if err != nil {
			return
		}
		t := l.gate.enter(nc.RemoteAddr())
		if t == nil {
			_ = nc.Close()
			continue
		}
		tuneTCP(nc)
		go func() {
			tc := tls.Server(nc, cfg)
			ctx, cancel := context.WithTimeout(context.Background(), tlsHandshakeTimeout)
			err := tc.HandshakeContext(ctx)
			cancel()
			if err != nil || tc.ConnectionState().NegotiatedProtocol != ALPN {
				_ = nc.Close()
				t.fail()
				t.end(false)
				return
			}
			m := newMuxConn(tc, tc, false)
			m.ticket = t
			t.releaseOnClose(m.ctx)
			l.deliver(m)
		}()
	}
}

// Close stops both carriers. Connections already accepted stay up.
func (l *Listener) Close() error {
	l.once.Do(func() {
		close(l.done)
		if l.ql != nil {
			_ = l.ql.Close()
		}
		if l.tl != nil {
			_ = l.tl.Close()
		}
	})
	l.wg.Wait()
	return nil
}

// Shutdown closes the listener and the UDP socket, which also ends every QUIC
// connection it carried.
func (l *Listener) Shutdown() error {
	_ = l.Close()
	if l.qtr != nil {
		err := l.qtr.Close()
		_ = l.udp.Close()
		return err
	}
	return nil
}
