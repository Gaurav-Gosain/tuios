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

const tlsHandshakeTimeout = 10 * time.Second

// Listener accepts TRP connections on one port, over UDP for QUIC and over
// TCP for the fallback carrier.
type Listener struct {
	id *Identity

	udp *net.UDPConn
	qtr *quic.Transport
	ql  *quic.EarlyListener
	tl  net.Listener
	wt  *wtEndpoint

	conns chan Conn
	done  chan struct{}
	once  sync.Once
	wg    sync.WaitGroup
}

// ListenOptions turns off one carrier, for tests and for servers behind a
// network that drops one of them.
type ListenOptions struct {
	NoQUIC bool
	NoTCP  bool
	// WebTransport also serves WebTransport sessions for browsers on the
	// UDP port, at WebTransportPath, chosen by ALPN h3. It needs QUIC. The
	// endpoint shows an ECDSA certificate valid for 13 days, because a
	// browser pins a certificate by its hash only up to 14 days, makes a
	// new one 3 days before the old one ends, and keeps the old one until
	// it ends. Any page may open a session: the session does nothing until
	// the client proves an authorized key over the nonce of the connection.
	// HTTP/3 needs unidirectional streams for its control and QPACK
	// streams, so the QUIC connections of the listener then take 16 of
	// them, which TRP never reads.
	WebTransport bool
	// CertChange, when set, is called after the WebTransport certificates
	// change, so the server can publish the new hashes.
	CertChange func()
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
	if opts.WebTransport && opts.NoQUIC {
		return nil, errors.New("trp: WebTransport needs QUIC")
	}
	l := &Listener{id: id, conns: make(chan Conn, muxAcceptQueue), done: make(chan struct{})}
	if opts.WebTransport {
		if l.wt, err = newWTEndpoint(l, opts.CertChange); err != nil {
			return nil, err
		}
	}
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
	if l.wt != nil {
		l.wg.Go(func() { l.wt.renewLoop(l.done) })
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
		tr := &quic.Transport{Conn: udp}
		tlsConf, qconf := l.id.serverTLS(), quicConfig()
		if l.wt != nil {
			tlsConf = l.wt.tlsFor(tlsConf)
			qconf.EnableStreamResetPartialDelivery = true
			qconf.MaxIncomingUniStreams = wtUniStreams
		}
		ql, err := tr.ListenEarly(tlsConf, qconf)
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

// WebTransportCertHashes are the SHA-256 hashes of the certificates of the
// WebTransport endpoint, the newest first. A browser pins them in
// serverCertificateHashes. Nil when the listener serves no WebTransport.
func (l *Listener) WebTransportCertHashes() [][32]byte {
	if l.wt == nil {
		return nil
	}
	return l.wt.hashes()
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
		if l.wt != nil && c.ConnectionState().TLS.NegotiatedProtocol == ALPNH3 {
			go l.wt.serve(c)
			continue
		}
		l.deliver(&quicConn{c: c})
	}
}

func (l *Listener) acceptTCP() {
	cfg := l.id.serverTLS()
	for {
		nc, err := l.tl.Accept()
		if err != nil {
			return
		}
		go func() {
			tc := tls.Server(nc, cfg)
			ctx, cancel := context.WithTimeout(context.Background(), tlsHandshakeTimeout)
			err := tc.HandshakeContext(ctx)
			cancel()
			if err != nil || tc.ConnectionState().NegotiatedProtocol != ALPN {
				_ = nc.Close()
				return
			}
			l.deliver(newMuxConn(tc, tc, false))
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
		if l.wt != nil {
			l.wt.close()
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
		return l.qtr.Close()
	}
	return nil
}
