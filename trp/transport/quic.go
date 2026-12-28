package transport

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/quic-go/quic-go"
)

const initialPacketSize = 1232

func quicConfig() *quic.Config {
	return &quic.Config{
		HandshakeIdleTimeout:  3 * time.Second,
		InitialPacketSize:     initialPacketSize,
		MaxIdleTimeout:        IdleTimeout,
		KeepAlivePeriod:       KeepAlive,
		MaxIncomingStreams:    MaxStreams,
		MaxIncomingUniStreams: -1,
		EnableDatagrams:       true,
		Allow0RTT:             true,
	}
}

type quicConn struct {
	c      *quic.Conn
	ticket *ticket
	probe  *stallProbe

	mu   sync.Mutex
	tr   *quic.Transport
	udp  net.PacketConn
	olds []*quic.Transport
	net  Network
}

func (q *quicConn) OpenStream(ctx context.Context) (Stream, error) {
	s, err := q.c.OpenStreamSync(ctx)
	if err != nil {
		return nil, mapQUICErr(err)
	}
	return quicStream{s, q.probe}, nil
}

func (q *quicConn) AcceptStream(ctx context.Context) (Stream, error) {
	s, err := q.c.AcceptStream(ctx)
	if err != nil {
		return nil, mapQUICErr(err)
	}
	return quicStream{s, q.probe}, nil
}

func (q *quicConn) admit()         { q.ticket.end(true) }
func (q *quicConn) fail()          { q.ticket.fail() }
func (q *quicConn) place() *ticket { return q.ticket }

func (q *quicConn) SendDatagram(b []byte) error { return mapQUICErr(q.c.SendDatagram(b)) }

func (q *quicConn) ReceiveDatagram(ctx context.Context) ([]byte, error) {
	for {
		b, err := q.c.ReceiveDatagram(ctx)
		if err != nil || len(b) > 0 {
			return b, mapQUICErr(err)
		}
	}
}

func (q *quicConn) NativeDatagrams() bool {
	st := q.c.ConnectionState().SupportsDatagrams
	return st.Local && st.Remote
}

func (q *quicConn) Kind() Kind                         { return KindQUIC }
func (q *quicConn) HandshakeComplete() <-chan struct{} { return q.c.HandshakeComplete() }
func (q *quicConn) Used0RTT() bool                     { return q.c.ConnectionState().Used0RTT }
func (q *quicConn) RTT() time.Duration                 { return q.RTTStats().Smoothed }

func (q *quicConn) LossStats() (sent, lost uint64) {
	s := q.c.ConnectionStats()
	return s.PacketsSent, s.PacketsLost
}

func (q *quicConn) RTTStats() RTTStats {
	return quicRTTStats(q.c.ConnectionStats())
}

func quicRTTStats(s quic.ConnectionStats) RTTStats {
	if s.MinRTT == 100*time.Millisecond && s.MeanDeviation == 0 {
		return RTTStats{Sent: s.PacketsSent, Lost: s.PacketsLost}
	}
	return RTTStats{Min: s.MinRTT, Smoothed: s.SmoothedRTT, Latest: s.LatestRTT, Sent: s.PacketsSent, Lost: s.PacketsLost}
}
func (q *quicConn) LocalAddr() net.Addr      { return q.c.LocalAddr() }
func (q *quicConn) RemoteAddr() net.Addr     { return q.c.RemoteAddr() }
func (q *quicConn) Context() context.Context { return q.c.Context() }

func (q *quicConn) ExportKeyingMaterial(label string, context []byte, length int) ([]byte, error) {
	cs := q.c.ConnectionState().TLS
	return cs.ExportKeyingMaterial(label, context, length)
}

func (q *quicConn) CloseWithError(code uint64, msg string) error {
	err := q.c.CloseWithError(quic.ApplicationErrorCode(code), msg)
	q.probe.stop()
	q.mu.Lock()
	trs := append(q.olds, q.tr)
	q.olds, q.tr = nil, nil
	q.mu.Unlock()
	for _, tr := range trs {
		if tr != nil {
			closeTransport(tr)
		}
	}
	return err
}

func closeTransport(tr *quic.Transport) {
	_ = tr.Close()
	_ = tr.Conn.Close()
}

func (q *quicConn) RetryAfterEarlyReject(ctx context.Context) error {
	_, err := q.c.NextConnection(ctx)
	return mapQUICErr(err)
}

func (q *quicConn) Migrate(ctx context.Context) error {
	if q.net != nil {
		return errors.New("trp: a connection on a network of its own cannot migrate")
	}
	q.mu.Lock()
	if q.tr == nil {
		q.mu.Unlock()
		return errors.New("trp: only a client connection can migrate")
	}
	q.mu.Unlock()
	udp, err := net.ListenUDP("udp", nil)
	if err != nil {
		return err
	}
	tr := &quic.Transport{Conn: udp}
	path, err := q.c.AddPath(tr)
	if err != nil {
		closeTransport(tr)
		return err
	}
	if err := path.Probe(ctx); err != nil {
		_ = path.Close()
		closeTransport(tr)
		return err
	}
	if err := path.Switch(); err != nil {
		_ = path.Close()
		closeTransport(tr)
		return err
	}
	q.mu.Lock()
	q.olds = append(q.olds, q.tr)
	q.tr = tr
	q.mu.Unlock()
	return nil
}

func mapQUICErr(err error) error {
	if err == nil {
		return nil
	}
	if ae := (*quic.ApplicationError)(nil); errors.As(err, &ae) {
		return &CloseError{Code: uint64(ae.ErrorCode), Reason: ae.ErrorMessage, Remote: ae.Remote}
	}
	if te := (*quic.TransportError)(nil); errors.As(err, &te) && te.Remote && (te.ErrorCode == quic.ConnectionRefused || te.ErrorCode == quic.ApplicationErrorErrorCode) {
		return fmt.Errorf("%w: %w", ErrDialRefused, err)
	}
	if errors.Is(err, quic.Err0RTTRejected) {
		return ErrEarlyRejected
	}
	if se := (*quic.StreamError)(nil); errors.As(err, &se) {
		return ErrStreamReset
	}
	return err
}

type quicStream struct {
	s     *quic.Stream
	probe *stallProbe
}

func (s quicStream) Read(p []byte) (int, error) {
	n, err := s.s.Read(p)
	return n, mapQUICErr(err)
}

func (s quicStream) Write(p []byte) (int, error) {
	n, err := s.s.Write(p)
	if n > 0 {
		s.probe.wrote()
	}
	return n, mapQUICErr(err)
}

func (s quicStream) CloseWrite() error { return s.s.Close() }

func (s quicStream) Close() error {
	s.s.CancelRead(0)
	return s.s.Close()
}

func (s quicStream) Abort(code uint64) {
	s.s.CancelRead(quic.StreamErrorCode(code))
	s.s.CancelWrite(quic.StreamErrorCode(code))
}

func (s quicStream) SetReadDeadline(t time.Time) error  { return s.s.SetReadDeadline(t) }
func (s quicStream) SetWriteDeadline(t time.Time) error { return s.s.SetWriteDeadline(t) }
func (s quicStream) ID() uint64                         { return uint64(s.s.StreamID()) }

func openUDP(ctx context.Context, n Network, addr string) (net.PacketConn, net.Addr, error) {
	if n != nil {
		return n.ListenPacket(ctx, addr)
	}
	raddr, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return nil, nil, err
	}
	udp, err := net.ListenUDP("udp", nil)
	if err != nil {
		return nil, nil, err
	}
	return udp, raddr, nil
}

func dialQUIC(ctx context.Context, n Network, addr string, tlsConf *tls.Config) (*quicConn, error) {
	udp, raddr, err := openUDP(ctx, n, addr)
	if err != nil {
		return nil, err
	}
	tr := &quic.Transport{Conn: udp}
	c, err := tr.DialEarly(ctx, raddr, tlsConf, quicConfig())
	if err != nil {
		closeTransport(tr)
		return nil, mapQUICErr(err)
	}
	return &quicConn{c: c, tr: tr, udp: udp, probe: newStallProbe(c), net: n}, nil
}
