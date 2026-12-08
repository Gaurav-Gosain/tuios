package transport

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
)

// WebTransportPath is the URL path of the WebTransport endpoint.
const WebTransportPath = "/trp"

// ALPNH3 is the ALPN of HTTP/3, which carries WebTransport.
const ALPNH3 = "h3"

const (
	wtCertLife   = 13 * 24 * time.Hour
	wtCertRenew  = 3 * 24 * time.Hour
	wtCertCheck  = time.Hour
	wtCertBefore = time.Hour
	wtUniStreams = 16
)

// ErrNoExporter reports a carrier without a TLS exporter the client can
// read. The key proof then signs the binding value of section 5.6.
var ErrNoExporter = errors.New("trp: this carrier has no TLS exporter")

// CertBound is a Conn without a TLS exporter, such as WebTransport from a
// browser. The client pins the server certificate by its SHA-256 hash, and
// the key proof signs a nonce and that hash (section 5.6 of the
// specification).
type CertBound interface {
	// CertHashes are the SHA-256 hashes of the DER certificates that the
	// server can have shown on this connection, the newest first.
	CertHashes() [][sha256.Size]byte
}

type wtCert struct {
	cert     tls.Certificate
	hash     [sha256.Size]byte
	notAfter time.Time
}

func newWTCert(now time.Time) (wtCert, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return wtCert{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 63))
	if err != nil {
		return wtCert{}, err
	}
	notBefore := now.Add(-wtCertBefore)
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "tuios"},
		NotBefore:    notBefore,
		NotAfter:     notBefore.Add(wtCertLife),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return wtCert{}, err
	}
	return wtCert{
		cert:     tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key},
		hash:     sha256.Sum256(der),
		notAfter: tmpl.NotAfter,
	}, nil
}

type wtEndpoint struct {
	l   *Listener
	srv *webtransport.Server

	mu       sync.Mutex
	certs    []wtCert
	onChange func()
}

type quicConnCtxKey struct{}

func newWTEndpoint(l *Listener, onChange func()) (*wtEndpoint, error) {
	c, err := newWTCert(time.Now())
	if err != nil {
		return nil, err
	}
	e := &wtEndpoint{l: l, certs: []wtCert{c}, onChange: onChange}
	mux := http.NewServeMux()
	mux.HandleFunc(WebTransportPath, e.upgrade)
	h3 := &http3.Server{
		Handler: mux,
		ConnContext: func(ctx context.Context, c *quic.Conn) context.Context {
			return context.WithValue(ctx, quicConnCtxKey{}, c)
		},
	}
	e.srv = &webtransport.Server{
		H3:          h3,
		CheckOrigin: func(*http.Request) bool { return true },
	}
	webtransport.ConfigureHTTP3Server(h3)
	return e, nil
}

func (e *wtEndpoint) hashes() [][sha256.Size]byte {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([][sha256.Size]byte, 0, len(e.certs))
	for i := len(e.certs) - 1; i >= 0; i-- {
		out = append(out, e.certs[i].hash)
	}
	return out
}

func (e *wtEndpoint) current() *tls.Certificate {
	e.mu.Lock()
	defer e.mu.Unlock()
	return &e.certs[len(e.certs)-1].cert
}

func (e *wtEndpoint) renew(now time.Time) error {
	e.mu.Lock()
	changed := false
	e.certs = slices.DeleteFunc(e.certs, func(c wtCert) bool {
		gone := !now.Before(c.notAfter)
		changed = changed || gone
		return gone
	})
	if len(e.certs) == 0 || e.certs[len(e.certs)-1].notAfter.Sub(now) < wtCertRenew {
		c, err := newWTCert(now)
		if err != nil {
			e.mu.Unlock()
			return err
		}
		e.certs = append(e.certs, c)
		if len(e.certs) > 2 {
			e.certs = e.certs[len(e.certs)-2:]
		}
		changed = true
	}
	onChange := e.onChange
	e.mu.Unlock()
	if changed && onChange != nil {
		onChange()
	}
	return nil
}

func (e *wtEndpoint) renewLoop(done <-chan struct{}) {
	t := time.NewTicker(wtCertCheck)
	defer t.Stop()
	for {
		select {
		case <-done:
			return
		case now := <-t.C:
			_ = e.renew(now)
		}
	}
}

func (e *wtEndpoint) tlsFor(base *tls.Config) *tls.Config {
	cfg := base.Clone()
	cfg.NextProtos = []string{ALPN, ALPNH3}
	cfg.GetConfigForClient = func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
		if slices.Contains(hello.SupportedProtos, ALPN) || !slices.Contains(hello.SupportedProtos, ALPNH3) {
			return nil, nil
		}
		return &tls.Config{
			Certificates: []tls.Certificate{*e.current()},
			NextProtos:   []string{ALPNH3},
			MinVersion:   tls.VersionTLS13,
		}, nil
	}
	return cfg
}

func (e *wtEndpoint) serve(c *quic.Conn) {
	if err := e.srv.ServeQUICConn(c); err != nil {
		_ = c.CloseWithError(0, "")
	}
}

func (e *wtEndpoint) upgrade(w http.ResponseWriter, r *http.Request) {
	s, err := e.srv.Upgrade(w, r)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	qc, _ := r.Context().Value(quicConnCtxKey{}).(*quic.Conn)
	e.l.deliver(&wtConn{s: s, qc: qc, hashes: e.hashes})
}

func (e *wtEndpoint) close() { _ = e.srv.Close() }

type wtConn struct {
	s      *webtransport.Session
	qc     *quic.Conn
	hashes func() [][sha256.Size]byte
}

var handshakeDoneCh = func() chan struct{} {
	c := make(chan struct{})
	close(c)
	return c
}()

func (w *wtConn) OpenStream(ctx context.Context) (Stream, error) {
	s, err := w.s.OpenStreamSync(ctx)
	if err != nil {
		return nil, w.mapErr(err)
	}
	return wtStream{s}, nil
}

func (w *wtConn) AcceptStream(ctx context.Context) (Stream, error) {
	s, err := w.s.AcceptStream(ctx)
	if err != nil {
		return nil, w.mapErr(err)
	}
	return wtStream{s}, nil
}

func (w *wtConn) SendDatagram(b []byte) error { return w.mapErr(w.s.SendDatagram(b)) }

func (w *wtConn) ReceiveDatagram(ctx context.Context) ([]byte, error) {
	b, err := w.s.ReceiveDatagram(ctx)
	return b, w.mapErr(err)
}

func (w *wtConn) NativeDatagrams() bool { return true }
func (w *wtConn) Kind() Kind            { return KindWebTransport }

func (w *wtConn) HandshakeComplete() <-chan struct{} { return handshakeDoneCh }
func (w *wtConn) Used0RTT() bool                     { return false }

func (w *wtConn) ExportKeyingMaterial(string, []byte, int) ([]byte, error) {
	return nil, ErrNoExporter
}

func (w *wtConn) CertHashes() [][sha256.Size]byte { return w.hashes() }

func (w *wtConn) RTT() time.Duration {
	if w.qc == nil {
		return 0
	}
	return w.qc.ConnectionStats().SmoothedRTT
}

func (w *wtConn) RTTStats() RTTStats {
	if w.qc == nil {
		return RTTStats{}
	}
	s := w.qc.ConnectionStats()
	return RTTStats{Min: s.MinRTT, Smoothed: s.SmoothedRTT, Latest: s.LatestRTT}
}

func (w *wtConn) LocalAddr() net.Addr      { return w.s.LocalAddr() }
func (w *wtConn) RemoteAddr() net.Addr     { return w.s.RemoteAddr() }
func (w *wtConn) Context() context.Context { return w.s.Context() }

func (w *wtConn) CloseWithError(code uint64, msg string) error {
	return w.s.CloseWithError(webtransport.SessionErrorCode(min(code, 1<<32-1)), msg)
}

func (w *wtConn) mapErr(err error) error {
	if err == nil {
		return nil
	}
	if w.s.Context().Err() != nil {
		if cause := wtCause(w.s); cause != nil {
			return cause
		}
		return ErrClosed
	}
	return err
}

func wtCause(s *webtransport.Session) error {
	if s.Context().Err() == nil {
		return nil
	}
	var se *webtransport.SessionError
	if errors.As(context.Cause(s.Context()), &se) {
		return &CloseError{Code: uint64(se.ErrorCode), Reason: se.Message, Remote: se.Remote}
	}
	return ErrClosed
}

type wtStream struct{ s *webtransport.Stream }

func (s wtStream) Read(b []byte) (int, error) {
	n, err := s.s.Read(b)
	return n, mapWTStreamErr(err)
}

func (s wtStream) Write(b []byte) (int, error) {
	n, err := s.s.Write(b)
	return n, mapWTStreamErr(err)
}

func (s wtStream) CloseWrite() error { return s.s.Close() }

func (s wtStream) Close() error {
	s.s.CancelRead(0)
	return s.s.Close()
}

func (s wtStream) Abort(code uint64) {
	c := webtransport.StreamErrorCode(min(code, 1<<32-1))
	s.s.CancelWrite(c)
	s.s.CancelRead(c)
}

func (s wtStream) SetReadDeadline(t time.Time) error  { return s.s.SetReadDeadline(t) }
func (s wtStream) SetWriteDeadline(t time.Time) error { return s.s.SetWriteDeadline(t) }
func (s wtStream) ID() uint64                         { return uint64(s.s.StreamID()) }

func mapWTStreamErr(err error) error {
	if se := (*webtransport.StreamError)(nil); errors.As(err, &se) {
		return ErrStreamReset
	}
	return err
}

// DialWebTransport opens a WebTransport session to url, such as
// "https://host:7878/trp", and accepts only the server certificate whose
// SHA-256 hash is certHash, as a browser does with serverCertificateHashes.
// It is the carrier of a browser, for tests and tools.
func DialWebTransport(ctx context.Context, url string, certHash [sha256.Size]byte) (Conn, error) {
	var qc *quic.Conn
	d := &webtransport.Transport{
		TLSClientConfig: &tls.Config{
			NextProtos:         []string{ALPNH3},
			MinVersion:         tls.VersionTLS13,
			InsecureSkipVerify: true, //nolint:gosec // the certificate is pinned by its hash in VerifyConnection
			VerifyConnection: func(cs tls.ConnectionState) error {
				if len(cs.PeerCertificates) == 0 || sha256.Sum256(cs.PeerCertificates[0].Raw) != certHash {
					return ErrPinMismatch
				}
				return nil
			},
		},
		QUICConfig: &quic.Config{
			HandshakeIdleTimeout:             3 * time.Second,
			MaxIdleTimeout:                   IdleTimeout,
			KeepAlivePeriod:                  KeepAlive,
			EnableDatagrams:                  true,
			EnableStreamResetPartialDelivery: true,
		},
	}
	d.DialAddr = func(ctx context.Context, addr string, tc *tls.Config, qcfg *quic.Config) (*quic.Conn, error) {
		c, err := quic.DialAddr(ctx, addr, tc, qcfg)
		qc = c
		return c, err
	}
	_, s, err := d.Dial(ctx, url, nil)
	if err != nil {
		return nil, err
	}
	return &wtConn{s: s, qc: qc, hashes: func() [][sha256.Size]byte { return [][sha256.Size]byte{certHash} }}, nil
}
