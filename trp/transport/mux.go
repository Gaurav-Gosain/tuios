package transport

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

const (
	muxHeaderSize   = 9
	muxMaxPayload   = 64 << 10
	muxChunk        = 16 << 10
	muxStreamWindow = 1 << 20
	muxConnWindow   = 16 << 20

	muxAcceptQueue   = MaxStreams
	muxDatagramQueue = 128
	muxControlQueue  = 512
	muxMaxReason     = 1024
)

type muxType uint8

const (
	muxOpen     muxType = 1
	muxData     muxType = 2
	muxFin      muxType = 3
	muxReset    muxType = 4
	muxWindow   muxType = 5
	muxDatagram muxType = 6
	muxClose    muxType = 7
	muxStop     muxType = 8
	muxPing     muxType = 9
	muxPong     muxType = 10
)

const (
	muxPingEvery = 200 * time.Millisecond
	muxPingFloor = 5 * time.Millisecond

	muxCloseGrace = 500 * time.Millisecond
	muxBusyLinger = 250 * time.Millisecond
)

// ErrMuxProtocol reports a frame that breaks the multiplexer rules. It closes
// the connection, because the byte stream cannot be trusted after it.
var ErrMuxProtocol = errors.New("trp: protocol error on the TCP carrier")

type muxFrame struct {
	typ     muxType
	stream  uint32
	payload []byte
}

func readMuxFrame(r io.Reader, hdr *[muxHeaderSize]byte, buf []byte) (muxFrame, error) {
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return muxFrame{}, err
	}
	f := muxFrame{typ: muxType(hdr[0]), stream: binary.BigEndian.Uint32(hdr[1:5])}
	if f.typ < muxOpen || f.typ > muxPong {
		return muxFrame{}, ErrMuxProtocol
	}
	n := binary.BigEndian.Uint32(hdr[5:9])
	if n > muxMaxPayload {
		return muxFrame{}, ErrMuxProtocol
	}
	if n > 0 {
		if cap(buf) < int(n) {
			buf = make([]byte, n)
		}
		f.payload = buf[:n]
		if _, err := io.ReadFull(r, f.payload); err != nil {
			return muxFrame{}, err
		}
	}
	return f, nil
}

func appendMuxFrame(dst []byte, t muxType, stream uint32, payload []byte) []byte {
	dst = append(dst, byte(t))
	dst = binary.BigEndian.AppendUint32(dst, stream)
	dst = binary.BigEndian.AppendUint32(dst, uint32(len(payload)))
	return append(dst, payload...)
}

type muxConn struct {
	nc     net.Conn
	raw    *countedConn
	tls    *tls.Conn
	client bool

	ctx    context.Context
	cancel context.CancelCauseFunc

	wl *prioLock

	control chan []byte

	accept    chan *muxStream
	datagrams chan []byte

	openMu sync.Mutex

	mu          sync.Mutex
	streams     map[uint32]*muxStream
	nextID      uint32
	peerHighest uint32
	peerOpen    int

	connRecvLimit uint64
	connRecvd     uint64
	connConsumed  uint64
	connSendLimit uint64
	connSent      uint64
	connSpace     chan struct{}

	closeErr error
	done     chan struct{}
	once     sync.Once

	ticket   *ticket
	admitted atomic.Bool
	heard    atomic.Bool
	round    time.Duration

	probe     atomic.Pointer[silenceProbe]
	pingArmed atomic.Bool
	bulkWrote atomic.Bool
	pingMu    sync.Mutex
	pingTimer *time.Timer
	pingAt    time.Time
	pingSeq   uint64
	srtt      time.Duration
	minRTT    time.Duration
	latest    time.Duration
}

func newMuxConn(nc net.Conn, tc *tls.Conn, client bool) *muxConn {
	ctx, cancel := context.WithCancelCause(context.Background())
	m := &muxConn{
		nc:            nc,
		tls:           tc,
		client:        client,
		ctx:           ctx,
		cancel:        cancel,
		wl:            newPrioLock(),
		control:       make(chan []byte, muxControlQueue),
		accept:        make(chan *muxStream, muxAcceptQueue),
		datagrams:     make(chan []byte, muxDatagramQueue),
		streams:       make(map[uint32]*muxStream),
		connRecvLimit: muxConnWindow,
		connSendLimit: muxConnWindow,
		connSpace:     make(chan struct{}, 1),
		done:          make(chan struct{}),
	}
	m.nextID = 2
	if client {
		m.nextID = 1
	}
	go m.readLoop()
	go m.controlLoop()
	return m
}

func (m *muxConn) armPing() {
	if !m.pingArmed.CompareAndSwap(false, true) {
		return
	}
	m.pingMu.Lock()
	defer m.pingMu.Unlock()
	wait := muxPingEvery
	if m.latest == 0 {
		wait = 0
	}
	if m.pingTimer == nil {
		m.pingTimer = time.AfterFunc(wait, m.ping)
		return
	}
	m.pingTimer.Reset(wait)
}

func (m *muxConn) ping() {
	m.pingArmed.Store(false)
	select {
	case <-m.done:
		return
	default:
	}
	m.pingMu.Lock()
	if !m.pingAt.IsZero() {
		m.pingMu.Unlock()
		return
	}
	m.pingSeq++
	m.pingAt = time.Now()
	seq := m.pingSeq
	m.pingMu.Unlock()
	m.queueControl(muxPing, 0, binary.BigEndian.AppendUint64(nil, seq))
}

func (m *muxConn) pong(payload []byte) {
	next, more := m.notePong(binary.BigEndian.Uint64(payload))
	if next != 0 {
		m.queueControl(muxPing, 0, binary.BigEndian.AppendUint64(nil, next))
	} else if more {
		m.armPing()
	}
}

func (m *muxConn) notePong(seq uint64) (next uint64, more bool) {
	m.pingMu.Lock()
	defer m.pingMu.Unlock()
	if seq != m.pingSeq || m.pingAt.IsZero() {
		return 0, false
	}
	sample := time.Since(m.pingAt)
	m.pingAt = time.Time{}
	more = m.probe.Load().answered()
	m.latest = sample
	if m.minRTT == 0 || sample < m.minRTT {
		m.minRTT = sample
	}
	if m.srtt == 0 {
		m.srtt = sample
	} else {
		m.srtt = (7*m.srtt + sample) / 8
	}
	if sample >= muxPingFloor && m.bulkWrote.Swap(false) {
		m.pingSeq++
		m.pingAt = time.Now()
		return m.pingSeq, false
	}
	return 0, more
}

func (m *muxConn) admit() {
	m.admitted.Store(true)
	m.ticket.end(true)
}

func (m *muxConn) fail()          { m.ticket.fail() }
func (m *muxConn) place() *ticket { return m.ticket }

func (m *muxConn) Kind() Kind                         { return KindTCP }
func (m *muxConn) NativeDatagrams() bool              { return false }
func (m *muxConn) Used0RTT() bool                     { return false }
func (m *muxConn) LocalAddr() net.Addr                { return m.nc.LocalAddr() }
func (m *muxConn) RemoteAddr() net.Addr               { return m.nc.RemoteAddr() }
func (m *muxConn) Context() context.Context           { return m.ctx }
func (m *muxConn) HandshakeComplete() <-chan struct{} { return closedChan }

var closedChan = func() chan struct{} { c := make(chan struct{}); close(c); return c }()

func (m *muxConn) ExportKeyingMaterial(label string, context []byte, length int) ([]byte, error) {
	if m.tls == nil {
		return nil, errors.New("trp: this connection has no TLS state")
	}
	cs := m.tls.ConnectionState()
	return cs.ExportKeyingMaterial(label, context, length)
}

func (m *muxConn) RTTStats() RTTStats {
	m.pingMu.Lock()
	defer m.pingMu.Unlock()
	every := m.srtt
	if every < muxPingFloor {
		every = muxPingEvery
	}
	st := RTTStats{Min: m.minRTT, Smoothed: m.srtt, Latest: m.latest, Every: every}
	if !m.pingAt.IsZero() {
		st.Waiting = time.Since(m.pingAt)
	}
	return st
}

func (m *muxConn) RTT() time.Duration {
	m.pingMu.Lock()
	defer m.pingMu.Unlock()
	return m.srtt
}

func (m *muxConn) err() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closeErr != nil {
		return m.closeErr
	}
	return ErrClosed
}

func (m *muxConn) shutdown(cause error) {
	m.once.Do(func() {
		if m.client && !m.heard.Load() {
			cause = refusedIfClosed(cause)
		}
		m.mu.Lock()
		m.closeErr = cause
		streams := make([]*muxStream, 0, len(m.streams))
		for _, s := range m.streams {
			streams = append(streams, s)
		}
		m.mu.Unlock()
		close(m.done)
		m.pingMu.Lock()
		if m.pingTimer != nil {
			m.pingTimer.Stop()
		}
		m.pingMu.Unlock()
		m.probe.Load().stop()
		m.cancel(cause)
		_ = m.nc.Close()
		for _, s := range streams {
			s.wake()
		}
	})
}

func (m *muxConn) CloseWithError(code uint64, msg string) error {
	if len(msg) > muxMaxReason {
		msg = msg[:muxMaxReason]
	}
	p := binary.BigEndian.AppendUint64(nil, code)
	p = append(p, msg...)
	_ = m.nc.SetWriteDeadline(time.Now().Add(time.Second))
	_, _ = m.writeFrame(true, muxClose, 0, p)
	m.shutdown(&CloseError{Code: code, Reason: msg})
	return nil
}

func (m *muxConn) closeBusy() {
	_ = m.nc.SetWriteDeadline(time.Now().Add(time.Second))
	if _, err := m.writeFrame(true, muxClose, 0, append(binary.BigEndian.AppendUint64(nil, CodeBusy), busyReason...)); err == nil {
		select {
		case <-m.done:
		case <-time.After(muxBusyLinger):
		}
	}
	m.shutdown(&CloseError{Code: CodeBusy, Reason: busyReason})
}

func (m *muxConn) writeFrame(urgent bool, t muxType, id uint32, payload []byte) (int, error) {
	b := appendMuxFrame(make([]byte, 0, muxHeaderSize+len(payload)), t, id, payload)
	n, err := m.writeRaw(urgent, b)
	return max(0, n-muxHeaderSize), err
}

func (m *muxConn) writeRaw(urgent bool, b []byte) (int, error) {
	m.wl.lock(urgent)
	defer m.wl.unlock()
	select {
	case <-m.done:
		return 0, m.err()
	default:
	}
	if b[0] == byte(muxPing) {
		m.probe.Load().pinging()
	}
	n, err := m.nc.Write(b)
	if n < len(b) && err == nil {
		err = io.ErrShortWrite
	}
	if err != nil {
		if closedByPeer(err) {
			select {
			case <-m.done:
			case <-time.After(muxCloseGrace):
			}
		}
		m.shutdown(err)
		return n, m.err()
	}
	if b[0] == byte(muxData) {
		m.probe.Load().wrote(n)
		m.armPing()
		if !urgent {
			m.bulkWrote.Store(true)
		}
	}
	return n, nil
}

func (m *muxConn) queueControl(t muxType, id uint32, payload []byte) {
	b := appendMuxFrame(nil, t, id, payload)
	select {
	case m.control <- b:
	default:
		m.shutdown(ErrMuxProtocol)
	}
}

func (m *muxConn) controlLoop() {
	for {
		select {
		case <-m.done:
			return
		case b := <-m.control:
			if _, err := m.writeRaw(true, b); err != nil {
				return
			}
		}
	}
}

func (m *muxConn) OpenStream(ctx context.Context) (Stream, error) {
	m.openMu.Lock()
	defer m.openMu.Unlock()
	m.mu.Lock()
	if m.closeErr != nil {
		err := m.closeErr
		m.mu.Unlock()
		return nil, err
	}
	if len(m.streams) >= 2*MaxStreams {
		m.mu.Unlock()
		return nil, ErrTooManyStreams
	}
	id := m.nextID
	m.nextID += 2
	s := newMuxStream(m, id, true)
	m.streams[id] = s
	m.mu.Unlock()
	if _, err := m.writeFrame(true, muxOpen, id, nil); err != nil {
		return nil, err
	}
	return s, nil
}

func (m *muxConn) AcceptStream(ctx context.Context) (Stream, error) {
	select {
	case s := <-m.accept:
		return s, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-m.done:
		return nil, m.err()
	}
}

func (m *muxConn) SendDatagram(b []byte) error {
	if len(b) > muxMaxPayload {
		return errors.New("trp: datagram is too large")
	}
	_, err := m.writeFrame(true, muxDatagram, 0, b)
	return err
}

func (m *muxConn) ReceiveDatagram(ctx context.Context) ([]byte, error) {
	select {
	case b := <-m.datagrams:
		return b, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-m.done:
		return nil, m.err()
	}
}

func (m *muxConn) readLoop() {
	var hdr [muxHeaderSize]byte
	buf := make([]byte, muxMaxPayload)
	for {
		f, err := readMuxFrame(m.nc, &hdr, buf)
		if err != nil {
			m.shutdown(err)
			return
		}
		m.heard.Store(true)
		if err := m.handle(f); err != nil {
			m.queueControl(muxClose, 0, binary.BigEndian.AppendUint64(nil, 1))
			m.shutdown(err)
			return
		}
	}
}

func (m *muxConn) peerInitiated(id uint32) bool {
	odd := id%2 == 1
	return odd != m.client
}

func (m *muxConn) handle(f muxFrame) error {
	switch f.typ {
	case muxDatagram:
		if f.stream != 0 {
			return ErrMuxProtocol
		}
		select {
		case m.datagrams <- append([]byte(nil), f.payload...):
		default:
		}
		return nil
	case muxPing, muxPong:
		if f.stream != 0 || len(f.payload) != 8 {
			return ErrMuxProtocol
		}
		if f.typ == muxPing {
			m.queueControl(muxPong, 0, append([]byte(nil), f.payload...))
		} else {
			m.pong(f.payload)
		}
		return nil
	case muxClose:
		if f.stream != 0 || len(f.payload) < 8 || len(f.payload) > 8+muxMaxReason {
			return ErrMuxProtocol
		}
		m.shutdown(&CloseError{
			Code:   binary.BigEndian.Uint64(f.payload),
			Reason: string(f.payload[8:]),
			Remote: true,
		})
		return nil
	case muxWindow:
		if len(f.payload) != 8 {
			return ErrMuxProtocol
		}
		limit := binary.BigEndian.Uint64(f.payload)
		if f.stream == 0 {
			m.mu.Lock()
			if limit > m.connSendLimit {
				m.connSendLimit = limit
			}
			streams := make([]*muxStream, 0, len(m.streams))
			for _, s := range m.streams {
				streams = append(streams, s)
			}
			m.mu.Unlock()
			for _, s := range streams {
				s.wake()
			}
			return nil
		}
	case muxOpen:
		if f.stream == 0 || len(f.payload) != 0 || !m.peerInitiated(f.stream) {
			return ErrMuxProtocol
		}
		m.mu.Lock()
		if f.stream <= m.peerHighest {
			m.mu.Unlock()
			return ErrMuxProtocol
		}
		first := m.peerHighest == 0
		m.peerHighest = f.stream
		if m.peerOpen >= MaxStreams || !m.client && !first && !m.admitted.Load() {
			m.mu.Unlock()
			m.queueControl(muxReset, f.stream, binary.BigEndian.AppendUint64(nil, 0))
			return nil
		}
		s := newMuxStream(m, f.stream, false)
		m.streams[f.stream] = s
		m.peerOpen++
		m.mu.Unlock()
		select {
		case m.accept <- s:
		default:
			s.Abort(0)
		}
		return nil
	}
	if f.stream == 0 {
		return ErrMuxProtocol
	}
	m.mu.Lock()
	s := m.streams[f.stream]
	known := f.stream <= m.peerHighest || !m.peerInitiated(f.stream) && f.stream < m.nextID
	if f.typ == muxData {
		n := uint64(len(f.payload))
		if m.connRecvd+n > m.connRecvLimit {
			m.mu.Unlock()
			return ErrMuxProtocol
		}
		m.connRecvd += n
	}
	m.mu.Unlock()
	if !known {
		return ErrMuxProtocol
	}
	if s == nil {
		if f.typ == muxData {
			m.consumed(uint64(len(f.payload)))
		}
		return nil
	}
	return s.handle(f)
}

func (m *muxConn) consumed(n uint64) {
	m.mu.Lock()
	m.connConsumed += n
	var send []byte
	if m.connRecvLimit-m.connConsumed < muxConnWindow/2 {
		m.connRecvLimit = m.connConsumed + muxConnWindow
		send = binary.BigEndian.AppendUint64(nil, m.connRecvLimit)
	}
	m.mu.Unlock()
	if send != nil {
		m.queueControl(muxWindow, 0, send)
	}
}

func (m *muxConn) forget(s *muxStream) {
	m.mu.Lock()
	if m.streams[s.id] == s {
		delete(m.streams, s.id)
		if m.peerInitiated(s.id) {
			m.peerOpen--
		}
	}
	m.mu.Unlock()
}

type muxStream struct {
	m  *muxConn
	id uint32

	bulk bool

	rsig chan struct{}
	wsig chan struct{}

	sendMu sync.Mutex

	mu         sync.Mutex
	buf        []byte
	recvd      uint64
	consumed   uint64
	recvLimit  uint64
	sent       uint64
	sendLimit  uint64
	recvFin    bool
	readClosed bool
	sentFin    bool
	reset      bool
	stopped    bool
	gone       bool
	rdl, wdl   time.Time
}

func newMuxStream(m *muxConn, id uint32, _ bool) *muxStream {
	return &muxStream{
		m:         m,
		id:        id,
		rsig:      make(chan struct{}, 1),
		wsig:      make(chan struct{}, 1),
		recvLimit: muxStreamWindow,
		sendLimit: muxStreamWindow,
	}
}

func (s *muxStream) ID() uint64 { return uint64(s.id) }

func (s *muxStream) SetBulk(on bool) {
	s.mu.Lock()
	s.bulk = on
	s.mu.Unlock()
}

func (s *muxStream) wake() {
	select {
	case s.rsig <- struct{}{}:
	default:
	}
	select {
	case s.wsig <- struct{}{}:
	default:
	}
}

func (s *muxStream) handle(f muxFrame) error {
	s.mu.Lock()
	switch f.typ {
	case muxData:
		n := uint64(len(f.payload))
		if s.recvFin || s.recvd+n > s.recvLimit {
			s.mu.Unlock()
			return ErrMuxProtocol
		}
		s.recvd += n
		if s.readClosed || s.reset {
			s.consumed += n
			s.mu.Unlock()
			s.m.consumed(n)
			return nil
		}
		s.buf = append(s.buf, f.payload...)
	case muxFin:
		s.recvFin = true
	case muxReset:
		s.reset = true
		n := uint64(len(s.buf))
		s.consumed += n
		s.buf = nil
		if n > 0 {
			defer s.m.consumed(n)
		}
	case muxStop:
		s.stopped = true
	case muxWindow:
		limit := binary.BigEndian.Uint64(f.payload)
		if limit > s.sendLimit {
			s.sendLimit = limit
		}
	default:
		s.mu.Unlock()
		return ErrMuxProtocol
	}
	done := s.finishedLocked()
	s.mu.Unlock()
	s.wake()
	if done {
		s.m.forget(s)
	}
	return nil
}

func (s *muxStream) finishedLocked() bool {
	if s.gone {
		return false
	}
	if s.reset || (s.sentFin || s.stopped) && (s.recvFin && len(s.buf) == 0 || s.readClosed) {
		s.gone = true
		return true
	}
	return false
}

func (s *muxStream) wait(sig chan struct{}, deadline time.Time) error {
	var timer <-chan time.Time
	if !deadline.IsZero() {
		d := time.Until(deadline)
		if d <= 0 {
			return os.ErrDeadlineExceeded
		}
		t := time.NewTimer(d)
		defer t.Stop()
		timer = t.C
	}
	select {
	case <-sig:
		return nil
	case <-s.m.done:
		return nil
	case <-timer:
		return os.ErrDeadlineExceeded
	}
}

func (s *muxStream) Read(p []byte) (int, error) {
	for {
		s.mu.Lock()
		if len(s.buf) > 0 {
			n := copy(p, s.buf)
			s.buf = s.buf[n:]
			if len(s.buf) == 0 {
				s.buf = nil
			}
			s.consumed += uint64(n)
			var send []byte
			if s.recvLimit-s.consumed < muxStreamWindow/2 && !s.recvFin {
				s.recvLimit = s.consumed + muxStreamWindow
				send = binary.BigEndian.AppendUint64(nil, s.recvLimit)
			}
			done := s.finishedLocked()
			s.mu.Unlock()
			s.m.consumed(uint64(n))
			if send != nil {
				s.m.queueControl(muxWindow, s.id, send)
			}
			if done {
				s.m.forget(s)
			}
			return n, nil
		}
		switch {
		case s.reset:
			s.mu.Unlock()
			return 0, ErrStreamReset
		case s.recvFin:
			s.mu.Unlock()
			return 0, io.EOF
		case s.readClosed:
			s.mu.Unlock()
			return 0, ErrClosed
		}
		deadline := s.rdl
		s.mu.Unlock()
		select {
		case <-s.m.done:
			return 0, s.m.err()
		default:
		}
		if err := s.wait(s.rsig, deadline); err != nil {
			return 0, err
		}
	}
}

func (s *muxStream) Write(p []byte) (int, error) {
	written := 0
	for len(p) > 0 {
		n, err := s.writeChunk(p[:min(len(p), muxChunk)])
		written += n
		p = p[n:]
		if err != nil {
			return written, err
		}
	}
	return written, nil
}

func (s *muxStream) writeChunk(p []byte) (int, error) {
	for {
		s.sendMu.Lock()
		s.mu.Lock()
		switch {
		case s.reset || s.stopped:
			s.mu.Unlock()
			s.sendMu.Unlock()
			return 0, ErrStreamReset
		case s.sentFin:
			s.mu.Unlock()
			s.sendMu.Unlock()
			return 0, ErrClosed
		}
		n := len(p)
		streamRoom := s.sendLimit - s.sent
		s.m.mu.Lock()
		connRoom := s.m.connSendLimit - s.m.connSent
		if room := min(streamRoom, connRoom); room > 0 {
			n = int(min(uint64(n), room))
			s.sent += uint64(n)
			s.m.connSent += uint64(n)
			s.m.mu.Unlock()
			bulk := s.bulk
			s.mu.Unlock()
			written, err := s.m.writeFrame(!bulk, muxData, s.id, p[:n])
			s.sendMu.Unlock()
			return written, err
		}
		s.m.mu.Unlock()
		deadline := s.wdl
		s.mu.Unlock()
		s.sendMu.Unlock()
		select {
		case <-s.m.done:
			return 0, s.m.err()
		default:
		}
		if err := s.wait(s.wsig, deadline); err != nil {
			return 0, err
		}
	}
}

func (s *muxStream) CloseWrite() error {
	s.sendMu.Lock()
	defer s.sendMu.Unlock()
	s.mu.Lock()
	if s.sentFin || s.reset {
		s.mu.Unlock()
		return nil
	}
	s.sentFin = true
	done := s.finishedLocked()
	bulk := s.bulk
	s.mu.Unlock()
	_, err := s.m.writeFrame(!bulk, muxFin, s.id, nil)
	if done {
		s.m.forget(s)
	}
	return err
}

func (s *muxStream) Close() error {
	s.mu.Lock()
	stop := !s.readClosed && !s.recvFin && !s.reset
	s.readClosed = true
	n := uint64(len(s.buf))
	s.consumed += n
	s.buf = nil
	s.mu.Unlock()
	if n > 0 {
		s.m.consumed(n)
	}
	if stop {
		s.m.queueControl(muxStop, s.id, binary.BigEndian.AppendUint64(nil, 0))
	}
	err := s.CloseWrite()
	s.mu.Lock()
	done := s.finishedLocked()
	s.mu.Unlock()
	if done {
		s.m.forget(s)
	}
	s.wake()
	return err
}

func (s *muxStream) Abort(code uint64) {
	s.mu.Lock()
	if s.reset {
		s.mu.Unlock()
		return
	}
	s.reset = true
	n := uint64(len(s.buf))
	s.consumed += n
	s.buf = nil
	s.mu.Unlock()
	if n > 0 {
		s.m.consumed(n)
	}
	s.m.queueControl(muxReset, s.id, binary.BigEndian.AppendUint64(nil, code))
	s.m.forget(s)
	s.wake()
}

func (s *muxStream) SetReadDeadline(t time.Time) error {
	s.mu.Lock()
	s.rdl = t
	s.mu.Unlock()
	s.wake()
	return nil
}

func (s *muxStream) SetWriteDeadline(t time.Time) error {
	s.mu.Lock()
	s.wdl = t
	s.mu.Unlock()
	s.wake()
	return nil
}

type prioLock struct {
	mu     sync.Mutex
	cond   *sync.Cond
	busy   bool
	urgent int
}

func newPrioLock() *prioLock {
	l := &prioLock{}
	l.cond = sync.NewCond(&l.mu)
	return l
}

func (l *prioLock) lock(urgent bool) {
	l.mu.Lock()
	if urgent {
		l.urgent++
		for l.busy {
			l.cond.Wait()
		}
		l.urgent--
	} else {
		for l.busy || l.urgent > 0 {
			l.cond.Wait()
		}
	}
	l.busy = true
	l.mu.Unlock()
}

func (l *prioLock) unlock() {
	l.mu.Lock()
	l.busy = false
	l.mu.Unlock()
	l.cond.Broadcast()
}
