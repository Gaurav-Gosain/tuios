package transport

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/quic-go/quic-go"
)

func quicConfig() *quic.Config {
	return &quic.Config{
		HandshakeIdleTimeout:  3 * time.Second,
		MaxIdleTimeout:        IdleTimeout,
		KeepAlivePeriod:       KeepAlive,
		MaxIncomingStreams:    MaxStreams,
		MaxIncomingUniStreams: -1,
		EnableDatagrams:       true,
		Allow0RTT:             true,
	}
}

type quicConn struct {
	c     *quic.Conn
	nudge *nudger

	mu   sync.Mutex
	tr   *quic.Transport
	udp  net.PacketConn
	olds []*quic.Transport
}

func (q *quicConn) OpenStream(ctx context.Context) (Stream, error) {
	s, err := q.c.OpenStreamSync(ctx)
	if err != nil {
		return nil, mapQUICErr(err)
	}
	return quicStream{s, q.nudge}, nil
}

func (q *quicConn) AcceptStream(ctx context.Context) (Stream, error) {
	s, err := q.c.AcceptStream(ctx)
	if err != nil {
		return nil, mapQUICErr(err)
	}
	return quicStream{s, q.nudge}, nil
}

func (q *quicConn) SendDatagram(b []byte) error { return mapQUICErr(q.c.SendDatagram(b)) }

func (q *quicConn) ReceiveDatagram(ctx context.Context) ([]byte, error) {
	b, err := q.c.ReceiveDatagram(ctx)
	return b, mapQUICErr(err)
}

func (q *quicConn) NativeDatagrams() bool {
	st := q.c.ConnectionState().SupportsDatagrams
	return st.Local && st.Remote
}

func (q *quicConn) Kind() Kind                         { return KindQUIC }
func (q *quicConn) HandshakeComplete() <-chan struct{} { return q.c.HandshakeComplete() }
func (q *quicConn) Used0RTT() bool                     { return q.c.ConnectionState().Used0RTT }
func (q *quicConn) RTT() time.Duration                 { return q.c.ConnectionStats().SmoothedRTT }

func (q *quicConn) RTTStats() RTTStats {
	s := q.c.ConnectionStats()
	return RTTStats{Min: s.MinRTT, Smoothed: s.SmoothedRTT, Latest: s.LatestRTT}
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
	q.mu.Lock()
	trs := append(q.olds, q.tr)
	q.olds, q.tr = nil, nil
	q.mu.Unlock()
	for _, tr := range trs {
		if tr != nil {
			_ = tr.Close()
		}
	}
	return err
}

func (q *quicConn) Migrate(ctx context.Context) error {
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
		_ = tr.Close()
		return err
	}
	if err := path.Probe(ctx); err != nil {
		_ = path.Close()
		_ = tr.Close()
		return err
	}
	if err := path.Switch(); err != nil {
		_ = path.Close()
		_ = tr.Close()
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
	if se := (*quic.StreamError)(nil); errors.As(err, &se) {
		return ErrStreamReset
	}
	return err
}

type quicStream struct {
	s *quic.Stream
	n *nudger
}

func (s quicStream) Read(p []byte) (int, error) {
	n, err := s.s.Read(p)
	return n, mapQUICErr(err)
}

func (s quicStream) Write(p []byte) (int, error) {
	n, err := s.s.Write(p)
	if n > 0 {
		s.n.wrote()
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

func dialQUIC(ctx context.Context, addr string, tlsConf *tls.Config) (*quicConn, error) {
	raddr, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return nil, err
	}
	udp, err := net.ListenUDP("udp", nil)
	if err != nil {
		return nil, err
	}
	tr := &quic.Transport{Conn: udp}
	c, err := tr.DialEarly(ctx, raddr, tlsConf, quicConfig())
	if err != nil {
		_ = tr.Close()
		return nil, err
	}
	return &quicConn{c: c, nudge: newNudger(c), tr: tr, udp: udp}, nil
}

// nudgeOff turns the nudge off, for a test that measures without it.
var nudgeOff atomic.Bool

// A nudger gets data through soon after a link outage ends. While packets go
// unanswered, QUIC doubles its probe timeout after each probe, so after a
// 10 s outage the next probe can be seconds away, and nothing moves until it
// goes. A nudger watches a connection that has written stream data. When no
// packet came back for a probe timeout, it sends an empty datagram every
// nudgeEvery until one does. The first nudge through gets an ack, the ack
// shows the lost packets, and QUIC sends them again at once. A connection that
// writes nothing starts no nudger, so an idle link sends no more than before.
type nudger struct {
	c      *quic.Conn
	writes atomic.Uint64
	armed  atomic.Bool
}

func newNudger(c *quic.Conn) *nudger { return &nudger{c: c} }

func (n *nudger) wrote() {
	if n == nil {
		return
	}
	n.writes.Add(1)
	if n.armed.Load() || !n.armed.CompareAndSwap(false, true) {
		return
	}
	go n.watch()
}

func (n *nudger) watch() {
	t := time.NewTimer(time.Hour)
	defer t.Stop()
	for {
		n.run(t)
		n.armed.Store(false)
		if n.c.Context().Err() != nil {
			return
		}
		// A write between the last look and the disarm found the nudger
		// armed and started none. Take it over here.
		if !n.armed.CompareAndSwap(false, true) {
			return
		}
	}
}

// run watches until the peer answers and nothing new was written since.
func (n *nudger) run(t *time.Timer) {
	st := n.c.ConnectionStats()
	recv, writes := st.PacketsReceived, n.writes.Load()
	t.Reset(nudgeAfter(st))
	for {
		select {
		case <-n.c.Context().Done():
			return
		case <-t.C:
		}
		st = n.c.ConnectionStats()
		if st.PacketsReceived != recv {
			w := n.writes.Load()
			if w == writes {
				return
			}
			recv, writes = st.PacketsReceived, w
			t.Reset(nudgeAfter(st))
			continue
		}
		if !nudgeOff.Load() {
			_ = n.c.SendDatagram(nil)
		}
		t.Reset(nudgeEvery(st))
	}
}

// nudgeAfter is how long a write waits for any packet before the first
// nudge: about one probe timeout of QUIC, so a live link never sees one.
func nudgeAfter(st quic.ConnectionStats) time.Duration {
	if st.SmoothedRTT == 0 {
		return 500 * time.Millisecond
	}
	return max(st.SmoothedRTT+4*st.MeanDeviation+50*time.Millisecond, 100*time.Millisecond)
}

// nudgeEvery is the gap between nudges. A link that comes back gets the
// lost data within about this gap and one round trip.
func nudgeEvery(st quic.ConnectionStats) time.Duration {
	return min(max(st.SmoothedRTT, 150*time.Millisecond), time.Second)
}
