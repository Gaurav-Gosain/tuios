// Package wt is the WebTransport carrier of TRP (section 2.5 of the
// specification), for browsers. A Listener serves WebTransport sessions over
// HTTP/3 on a UDP port of its own, at Path, and hands each one out as a
// transport.Conn that a TRP server accepts like any other. It lives apart from
// package transport so that a program that serves no browser does not link
// HTTP/3.
package wt

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"net"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/quic-go/quic-go"
	"github.com/quic-go/quic-go/http3"
	"github.com/quic-go/webtransport-go"

	"tuios.dev/trp/transport"
)

// Path is the URL path of the WebTransport endpoint.
const Path = "/trp"

// ALPN is the ALPN of HTTP/3, which carries WebTransport.
const ALPN = "h3"

// A browser pins a certificate by its hash (serverCertificateHashes) only
// when it is valid for at most 14 days and has an ECDSA key.
const (
	CertLife  = 13 * 24 * time.Hour
	CertRenew = 3 * 24 * time.Hour
)

const (
	certCheck  = time.Hour
	certBefore = time.Hour
)

type cert struct {
	tls      tls.Certificate
	hash     [sha256.Size]byte
	notAfter time.Time
}

func newCert(now time.Time) (cert, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return cert{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 63))
	if err != nil {
		return cert{}, err
	}
	notBefore := now.Add(-certBefore)
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "tuios"},
		NotBefore:    notBefore,
		NotAfter:     notBefore.Add(CertLife),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return cert{}, err
	}
	return cert{
		tls:      tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key},
		hash:     sha256.Sum256(der),
		notAfter: tmpl.NotAfter,
	}, nil
}

// Options sets up a Listener.
type Options struct {
	// CertChange, when set, is called after the certificates change, so the
	// server can publish the new hashes.
	CertChange func()
}

// Listener serves WebTransport sessions for TRP. It shows a self-signed
// ECDSA certificate valid for CertLife, makes a new one CertRenew before the
// old one ends, and keeps the old one until it ends. Any page may open a
// session: the session does nothing until the client proves an authorized
// key over the nonce of the connection.
type Listener struct {
	udp *net.UDPConn
	tr  *quic.Transport
	ql  *quic.Listener
	srv *webtransport.Server

	conns chan transport.Conn
	done  chan struct{}
	once  sync.Once
	wg    sync.WaitGroup

	mu       sync.Mutex
	certs    []cert
	onChange func()
}

type quicConnKey struct{}

// Listen serves WebTransport on the UDP address addr.
func Listen(addr string, opts Options) (*Listener, error) {
	c, err := newCert(time.Now())
	if err != nil {
		return nil, err
	}
	ua, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return nil, err
	}
	udp, err := net.ListenUDP("udp", ua)
	if err != nil {
		return nil, err
	}
	l := &Listener{udp: udp, conns: make(chan transport.Conn, 16), done: make(chan struct{}), certs: []cert{c}, onChange: opts.CertChange}
	mux := http.NewServeMux()
	mux.HandleFunc(Path, l.upgrade)
	h3 := &http3.Server{
		Handler: mux,
		ConnContext: func(ctx context.Context, c *quic.Conn) context.Context {
			return context.WithValue(ctx, quicConnKey{}, c)
		},
	}
	l.srv = &webtransport.Server{H3: h3, CheckOrigin: func(*http.Request) bool { return true }}
	webtransport.ConfigureHTTP3Server(h3)
	tlsConf := &tls.Config{
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return l.current(), nil },
		NextProtos:     []string{ALPN},
		MinVersion:     tls.VersionTLS13,
	}
	qconf := &quic.Config{
		HandshakeIdleTimeout:             3 * time.Second,
		MaxIdleTimeout:                   transport.IdleTimeout,
		KeepAlivePeriod:                  transport.KeepAlive,
		MaxIncomingStreams:               transport.MaxStreams,
		EnableDatagrams:                  true,
		EnableStreamResetPartialDelivery: true,
	}
	l.tr = &quic.Transport{Conn: udp}
	if l.ql, err = l.tr.Listen(tlsConf, qconf); err != nil {
		_ = l.tr.Close()
		return nil, err
	}
	l.wg.Go(l.acceptLoop)
	l.wg.Go(l.renewLoop)
	return l, nil
}

// Addr is the UDP address the listener serves.
func (l *Listener) Addr() net.Addr { return l.udp.LocalAddr() }

// CertHashes are the SHA-256 hashes of the DER certificates in use, the
// newest first. A browser pins the newest one.
func (l *Listener) CertHashes() [][sha256.Size]byte {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([][sha256.Size]byte, 0, len(l.certs))
	for i := len(l.certs) - 1; i >= 0; i-- {
		out = append(out, l.certs[i].hash)
	}
	return out
}

// Accept waits for the next WebTransport session.
func (l *Listener) Accept(ctx context.Context) (transport.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-l.done:
		return nil, transport.ErrClosed
	}
}

// Close stops the listener and ends every session it carried.
func (l *Listener) Close() error {
	l.once.Do(func() {
		close(l.done)
		_ = l.srv.Close()
		_ = l.ql.Close()
		_ = l.tr.Close()
	})
	l.wg.Wait()
	return nil
}

func (l *Listener) current() *tls.Certificate {
	l.mu.Lock()
	defer l.mu.Unlock()
	return &l.certs[len(l.certs)-1].tls
}

func (l *Listener) renew(now time.Time) error {
	l.mu.Lock()
	changed := false
	l.certs = slices.DeleteFunc(l.certs, func(c cert) bool {
		gone := !now.Before(c.notAfter)
		changed = changed || gone
		return gone
	})
	if len(l.certs) == 0 || l.certs[len(l.certs)-1].notAfter.Sub(now) < CertRenew {
		c, err := newCert(now)
		if err != nil {
			l.mu.Unlock()
			return err
		}
		l.certs = append(l.certs, c)
		if len(l.certs) > 2 {
			l.certs = l.certs[len(l.certs)-2:]
		}
		changed = true
	}
	onChange := l.onChange
	l.mu.Unlock()
	if changed && onChange != nil {
		onChange()
	}
	return nil
}

func (l *Listener) renewLoop() {
	t := time.NewTicker(certCheck)
	defer t.Stop()
	for {
		select {
		case <-l.done:
			return
		case now := <-t.C:
			_ = l.renew(now)
		}
	}
}

func (l *Listener) acceptLoop() {
	for {
		c, err := l.ql.Accept(context.Background())
		if err != nil {
			return
		}
		go func() {
			if err := l.srv.ServeQUICConn(c); err != nil {
				_ = c.CloseWithError(0, "")
			}
		}()
	}
}

func (l *Listener) upgrade(w http.ResponseWriter, r *http.Request) {
	s, err := l.srv.Upgrade(w, r)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	qc, _ := r.Context().Value(quicConnKey{}).(*quic.Conn)
	c := &conn{s: s, qc: qc, hashes: l.CertHashes}
	select {
	case l.conns <- c:
	case <-l.done:
		_ = c.CloseWithError(0, "server is closing")
	}
}

// Dial opens a WebTransport session to url, such as "https://host:port/trp",
// and accepts only the server certificate whose SHA-256 hash is certHash, as
// a browser does with serverCertificateHashes. It is the carrier of a
// browser, for tests and tools.
func Dial(ctx context.Context, url string, certHash [sha256.Size]byte) (transport.Conn, error) {
	var qc *quic.Conn
	d := &webtransport.Transport{
		TLSClientConfig: &tls.Config{
			NextProtos:         []string{ALPN},
			MinVersion:         tls.VersionTLS13,
			InsecureSkipVerify: true, //nolint:gosec // the certificate is pinned by its hash in VerifyConnection
			VerifyConnection: func(cs tls.ConnectionState) error {
				if len(cs.PeerCertificates) == 0 || sha256.Sum256(cs.PeerCertificates[0].Raw) != certHash {
					return transport.ErrPinMismatch
				}
				return nil
			},
		},
		QUICConfig: &quic.Config{
			HandshakeIdleTimeout:             3 * time.Second,
			MaxIdleTimeout:                   transport.IdleTimeout,
			KeepAlivePeriod:                  transport.KeepAlive,
			EnableDatagrams:                  true,
			EnableStreamResetPartialDelivery: true,
		},
		DialAddr: func(ctx context.Context, addr string, tc *tls.Config, qcfg *quic.Config) (*quic.Conn, error) {
			c, err := quic.DialAddr(ctx, addr, tc, qcfg)
			qc = c
			return c, err
		},
	}
	_, s, err := d.Dial(ctx, url, nil)
	if err != nil {
		return nil, err
	}
	return &conn{s: s, qc: qc, hashes: func() [][sha256.Size]byte { return [][sha256.Size]byte{certHash} }}, nil
}

type conn struct {
	s      *webtransport.Session
	qc     *quic.Conn
	hashes func() [][sha256.Size]byte
}

var handshakeDone = func() chan struct{} {
	c := make(chan struct{})
	close(c)
	return c
}()

func (c *conn) OpenStream(ctx context.Context) (transport.Stream, error) {
	s, err := c.s.OpenStreamSync(ctx)
	if err != nil {
		return nil, c.mapErr(err)
	}
	return stream{s}, nil
}

func (c *conn) AcceptStream(ctx context.Context) (transport.Stream, error) {
	s, err := c.s.AcceptStream(ctx)
	if err != nil {
		return nil, c.mapErr(err)
	}
	return stream{s}, nil
}

func (c *conn) SendDatagram(b []byte) error { return c.mapErr(c.s.SendDatagram(b)) }

func (c *conn) ReceiveDatagram(ctx context.Context) ([]byte, error) {
	b, err := c.s.ReceiveDatagram(ctx)
	return b, c.mapErr(err)
}

func (c *conn) NativeDatagrams() bool              { return true }
func (c *conn) Kind() transport.Kind               { return transport.KindWebTransport }
func (c *conn) HandshakeComplete() <-chan struct{} { return handshakeDone }
func (c *conn) Used0RTT() bool                     { return false }
func (c *conn) CertHashes() [][sha256.Size]byte    { return c.hashes() }
func (c *conn) LocalAddr() net.Addr                { return c.s.LocalAddr() }
func (c *conn) RemoteAddr() net.Addr               { return c.s.RemoteAddr() }
func (c *conn) Context() context.Context           { return c.s.Context() }
func (c *conn) CloseCause() error                  { return sessionCause(c.s) }

func (c *conn) ExportKeyingMaterial(string, []byte, int) ([]byte, error) {
	return nil, transport.ErrNoExporter
}

func (c *conn) RTT() time.Duration {
	if c.qc == nil {
		return 0
	}
	return c.qc.ConnectionStats().SmoothedRTT
}

func (c *conn) RTTStats() transport.RTTStats {
	if c.qc == nil {
		return transport.RTTStats{}
	}
	s := c.qc.ConnectionStats()
	return transport.RTTStats{Min: s.MinRTT, Smoothed: s.SmoothedRTT, Latest: s.LatestRTT}
}

func (c *conn) CloseWithError(code uint64, msg string) error {
	return c.s.CloseWithError(webtransport.SessionErrorCode(min(code, 1<<32-1)), msg)
}

func (c *conn) mapErr(err error) error {
	if err == nil {
		return nil
	}
	if c.s.Context().Err() != nil {
		if cause := sessionCause(c.s); cause != nil {
			return cause
		}
		return transport.ErrClosed
	}
	return err
}

func sessionCause(s *webtransport.Session) error {
	if s.Context().Err() == nil {
		return nil
	}
	if se := (*webtransport.SessionError)(nil); errors.As(context.Cause(s.Context()), &se) {
		return &transport.CloseError{Code: uint64(se.ErrorCode), Reason: se.Message, Remote: se.Remote}
	}
	return transport.ErrClosed
}

type stream struct{ s *webtransport.Stream }

func (s stream) Read(b []byte) (int, error) {
	n, err := s.s.Read(b)
	return n, mapStreamErr(err)
}

func (s stream) Write(b []byte) (int, error) {
	n, err := s.s.Write(b)
	return n, mapStreamErr(err)
}

func (s stream) CloseWrite() error { return s.s.Close() }

func (s stream) Close() error {
	s.s.CancelRead(0)
	return s.s.Close()
}

func (s stream) Abort(code uint64) {
	c := webtransport.StreamErrorCode(min(code, 1<<32-1))
	s.s.CancelWrite(c)
	s.s.CancelRead(c)
}

func (s stream) SetReadDeadline(t time.Time) error  { return s.s.SetReadDeadline(t) }
func (s stream) SetWriteDeadline(t time.Time) error { return s.s.SetWriteDeadline(t) }
func (s stream) ID() uint64                         { return uint64(s.s.StreamID()) }

func mapStreamErr(err error) error {
	if se := (*webtransport.StreamError)(nil); errors.As(err, &se) {
		return transport.ErrStreamReset
	}
	return err
}
