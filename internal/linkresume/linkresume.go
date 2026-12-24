// Package linkresume carries one byte stream of a host link across a change
// of TRP connection. Each side keeps the bytes it sent until the peer
// acknowledges them. After a resume each side tells the other how much it
// got, and sends again only what the other did not get, so the stream goes on
// with no gap and no repeat.
//
// On the carrier a stream is a run of frames: a type byte, a uvarint length
// and the payload. Data carries bytes, Ack the count of bytes received so
// far, Fin the end of the writes, and Close the end of the stream.
package linkresume

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"sync"
	"time"
)

// Cap is the TRP session capability bit of resumable link streams. A client
// asks for it in its Hello, and a server that has it keeps the bit.
const Cap uint64 = 1 << 16

const (
	frameData  = 1
	frameAck   = 2
	frameFin   = 3
	frameClose = 4
)

const (
	// DefaultWindow is the most bytes one side holds that the peer has not
	// acknowledged, and the most it holds that its reader has not read.
	DefaultWindow = 4 << 20
	// DefaultPark is how long a stream with no carrier waits for a resume.
	DefaultPark = 30 * time.Minute

	maxChunk = 16 << 10
	maxFrame = 64 << 10
	ackEvery = 64 << 10
	ackDelay = 50 * time.Millisecond
)

var (
	// ErrGone reports a stream that lost its carrier and was not resumed in
	// time.
	ErrGone = errors.New("the link stream lost its connection and did not resume in time")
	// ErrClosed reports use of a stream after Close.
	ErrClosed = errors.New("the link stream is closed")
	// ErrDesync reports a peer whose count of bytes does not fit what this
	// side sent.
	ErrDesync = errors.New("the two ends of the link stream do not agree on the bytes sent")
	errFrame  = errors.New("the link stream carried a malformed frame")
)

// Options sets up a Conn.
type Options struct {
	// Window overrides DefaultWindow when not zero.
	Window int
	// Park overrides DefaultPark when not zero.
	Park time.Duration
	// OnLost, when set, runs in its own goroutine each time the carrier
	// breaks while the stream is still open.
	OnLost func()
}

// Conn is one end of a resumable stream. It starts with no carrier: writes
// wait in its buffer until Attach gives it one.
type Conn struct {
	window int
	park   time.Duration
	onLost func()

	wmu sync.Mutex

	mu      sync.Mutex
	changed chan struct{}
	cur     io.ReadWriteCloser
	gen     uint64

	base    uint64
	unacked []byte
	fin     bool

	recvd   uint64
	ackSent uint64
	rbuf    []byte
	eof     bool
	shut    bool

	closed   bool
	err      error
	parked   *time.Timer
	ackTimer *time.Timer
	ackKick  chan struct{}
	rdl, wdl time.Time
	done     chan struct{}
}

// New returns a Conn with no carrier yet.
func New(opts Options) *Conn {
	c := &Conn{window: opts.Window, park: opts.Park, onLost: opts.OnLost, changed: make(chan struct{}), ackKick: make(chan struct{}, 1), done: make(chan struct{})}
	if c.window <= 0 {
		c.window = DefaultWindow
	}
	if c.park <= 0 {
		c.park = DefaultPark
	}
	c.parked = time.AfterFunc(c.park, func() { c.fail(ErrGone) })
	go c.acker()
	return c
}

// Done is closed when the stream has ended for good.
func (c *Conn) Done() <-chan struct{} { return c.done }

// Err is why the stream ended, or nil.
func (c *Conn) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// Received is the count of bytes this side has taken from the peer. A
// resume tells the peer this count.
func (c *Conn) Received() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.recvd
}

// Attached reports whether the stream has a carrier now.
func (c *Conn) Attached() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cur != nil
}

func (c *Conn) wakeLocked() {
	close(c.changed)
	c.changed = make(chan struct{})
}

// Attach gives the stream a new carrier. peerRecvd is the count of bytes the
// peer has taken. Attach first sends this side's count, then every byte the
// peer did not take, and then reads the carrier. The old carrier, if any, is
// closed.
func (c *Conn) Attach(st io.ReadWriteCloser, peerRecvd uint64) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	c.mu.Lock()
	if c.err != nil {
		err := c.err
		c.mu.Unlock()
		_ = st.Close()
		return err
	}
	if peerRecvd < c.base || peerRecvd-c.base > uint64(len(c.unacked)) {
		c.mu.Unlock()
		_ = st.Close()
		c.fail(ErrDesync)
		return ErrDesync
	}
	c.trimLocked(peerRecvd)
	old := c.cur
	c.cur = st
	c.gen++
	gen := c.gen
	c.parked.Stop()
	pending := append([]byte(nil), c.unacked...)
	fin, closed, recvd := c.fin, c.closed, c.recvd
	c.ackSent = recvd
	c.wakeLocked()
	c.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
	go c.readLoop(st, gen)
	err := writeFrame(st, frameAck, binary.AppendUvarint(nil, recvd))
	for len(pending) > 0 && err == nil {
		n := min(len(pending), maxChunk)
		err = writeFrame(st, frameData, pending[:n])
		pending = pending[n:]
	}
	if err == nil && fin {
		err = writeFrame(st, frameFin, nil)
	}
	if err == nil && closed {
		err = writeFrame(st, frameClose, nil)
	}
	if err != nil {
		c.lost(gen, st)
	}
	return nil
}

func (c *Conn) trimLocked(acked uint64) {
	n := acked - c.base
	if n == 0 {
		return
	}
	c.unacked = c.unacked[n:]
	if len(c.unacked) == 0 {
		c.unacked = nil
	}
	c.base = acked
}

func (c *Conn) lost(gen uint64, st io.ReadWriteCloser) {
	c.mu.Lock()
	if c.gen != gen || c.cur != st {
		c.mu.Unlock()
		return
	}
	c.cur = nil
	c.gen++
	if c.shut {
		c.mu.Unlock()
		_ = st.Close()
		c.finish(nil)
		return
	}
	ended := c.err != nil
	if !ended {
		c.parked.Reset(c.park)
	}
	c.wakeLocked()
	c.mu.Unlock()
	_ = st.Close()
	if !ended && c.onLost != nil {
		go c.onLost()
	}
}

func (c *Conn) fail(err error) {
	c.mu.Lock()
	if c.err != nil {
		c.mu.Unlock()
		return
	}
	c.err = err
	cur := c.cur
	c.cur = nil
	c.gen++
	c.parked.Stop()
	if c.ackTimer != nil {
		c.ackTimer.Stop()
	}
	c.wakeLocked()
	close(c.done)
	c.mu.Unlock()
	if cur != nil {
		_ = cur.Close()
	}
}

func (c *Conn) finish(err error) {
	if err == nil {
		err = ErrClosed
	}
	c.fail(err)
}

// Fail ends the stream with err, as when the session it belongs to is gone.
func (c *Conn) Fail(err error) { c.fail(err) }

func (c *Conn) readLoop(st io.ReadWriteCloser, gen uint64) {
	br := bufio.NewReaderSize(st, 32<<10)
	buf := make([]byte, maxFrame)
	for {
		typ, payload, err := readFrame(br, buf)
		if err != nil {
			c.lost(gen, st)
			return
		}
		c.mu.Lock()
		if c.gen != gen {
			c.mu.Unlock()
			return
		}
		switch typ {
		case frameData:
			for len(c.rbuf) >= c.window && c.gen == gen && c.err == nil && !c.closed {
				ch := c.changed
				c.mu.Unlock()
				<-ch
				c.mu.Lock()
			}
			if c.gen != gen || c.err != nil {
				c.mu.Unlock()
				return
			}
			if !c.closed {
				c.rbuf = append(c.rbuf, payload...)
			}
			c.recvd += uint64(len(payload))
			c.scheduleAckLocked()
		case frameAck:
			v, n := binary.Uvarint(payload)
			if n <= 0 || v < c.base || v-c.base > uint64(len(c.unacked)) {
				c.mu.Unlock()
				c.lost(gen, st)
				return
			}
			c.trimLocked(v)
		case frameFin:
			c.eof = true
		case frameClose:
			c.eof, c.shut = true, true
			select {
			case c.ackKick <- struct{}{}:
			default:
			}
		default:
			c.mu.Unlock()
			c.lost(gen, st)
			return
		}
		over := c.closed && (c.shut || len(c.unacked) == 0)
		c.wakeLocked()
		c.mu.Unlock()
		if over {
			c.finish(nil)
			return
		}
	}
}

func (c *Conn) scheduleAckLocked() {
	if c.recvd-c.ackSent >= ackEvery {
		select {
		case c.ackKick <- struct{}{}:
		default:
		}
		return
	}
	if c.ackTimer == nil {
		c.ackTimer = time.AfterFunc(ackDelay, func() {
			select {
			case c.ackKick <- struct{}{}:
			default:
			}
		})
		return
	}
	c.ackTimer.Reset(ackDelay)
}

func (c *Conn) acker() {
	for {
		select {
		case <-c.done:
			return
		case <-c.ackKick:
		}
		c.wmu.Lock()
		c.mu.Lock()
		cur, gen, v := c.cur, c.gen, c.recvd
		send := cur != nil && v != c.ackSent
		if send {
			c.ackSent = v
		}
		c.mu.Unlock()
		if send {
			if err := writeFrame(cur, frameAck, binary.AppendUvarint(nil, v)); err != nil {
				c.wmu.Unlock()
				c.lost(gen, cur)
				continue
			}
		}
		c.wmu.Unlock()
	}
}

func (c *Conn) wait(ch chan struct{}, deadline time.Time) error {
	if deadline.IsZero() {
		select {
		case <-ch:
		case <-c.done:
		}
		return nil
	}
	d := time.Until(deadline)
	if d <= 0 {
		return os.ErrDeadlineExceeded
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ch:
	case <-c.done:
	case <-t.C:
		return os.ErrDeadlineExceeded
	}
	return nil
}

// Read reads bytes the peer sent. It waits through a lost carrier until the
// stream resumes or ends.
func (c *Conn) Read(p []byte) (int, error) {
	c.mu.Lock()
	for {
		if len(c.rbuf) > 0 {
			full := len(c.rbuf) >= c.window
			n := copy(p, c.rbuf)
			c.rbuf = c.rbuf[n:]
			if len(c.rbuf) == 0 {
				c.rbuf = nil
			}
			if full {
				c.wakeLocked()
			}
			c.mu.Unlock()
			return n, nil
		}
		switch {
		case c.eof:
			c.mu.Unlock()
			return 0, io.EOF
		case c.closed:
			c.mu.Unlock()
			return 0, ErrClosed
		case c.err != nil:
			err := c.err
			c.mu.Unlock()
			return 0, err
		}
		ch, dl := c.changed, c.rdl
		c.mu.Unlock()
		if err := c.wait(ch, dl); err != nil {
			return 0, err
		}
		c.mu.Lock()
	}
}

func (c *Conn) writeErrLocked() error {
	switch {
	case c.closed:
		return ErrClosed
	case c.err != nil:
		return c.err
	case c.shut:
		return io.ErrClosedPipe
	case c.fin:
		return ErrClosed
	}
	return nil
}

// Write keeps p until the peer acknowledges it and sends it on the carrier
// when there is one. It waits while the peer holds a full window.
func (c *Conn) Write(p []byte) (int, error) {
	written := 0
	for len(p) > 0 {
		c.mu.Lock()
		for {
			if err := c.writeErrLocked(); err != nil {
				c.mu.Unlock()
				return written, err
			}
			if len(c.unacked) < c.window {
				break
			}
			ch, dl := c.changed, c.wdl
			c.mu.Unlock()
			if err := c.wait(ch, dl); err != nil {
				return written, err
			}
			c.mu.Lock()
		}
		n := min(len(p), maxChunk, c.window-len(c.unacked))
		c.mu.Unlock()

		c.wmu.Lock()
		c.mu.Lock()
		if err := c.writeErrLocked(); err != nil {
			c.mu.Unlock()
			c.wmu.Unlock()
			return written, err
		}
		c.unacked = append(c.unacked, p[:n]...)
		cur, gen := c.cur, c.gen
		c.mu.Unlock()
		if cur != nil {
			if err := writeFrame(cur, frameData, p[:n]); err != nil {
				c.lost(gen, cur)
			}
		}
		c.wmu.Unlock()
		written += n
		p = p[n:]
	}
	return written, nil
}

// CloseWrite ends this side's writes. The peer reads io.EOF after the last
// byte, also across a resume.
func (c *Conn) CloseWrite() error {
	return c.sendEnd(false)
}

// Close ends the stream. Bytes already written still reach the peer if the
// carrier holds, or when the stream resumes before it is given up.
func (c *Conn) Close() error {
	return c.sendEnd(true)
}

func (c *Conn) sendEnd(all bool) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	c.mu.Lock()
	if c.err != nil || c.closed || (!all && c.fin) {
		c.mu.Unlock()
		return nil
	}
	typ := byte(frameFin)
	if all {
		c.closed = true
		typ = frameClose
	} else {
		c.fin = true
	}
	shut := c.shut
	cur, gen := c.cur, c.gen
	c.wakeLocked()
	c.mu.Unlock()
	if all && shut {
		c.finish(nil)
		return nil
	}
	if cur == nil {
		return nil
	}
	if err := writeFrame(cur, typ, nil); err != nil {
		c.lost(gen, cur)
		return nil
	}
	c.mu.Lock()
	over := all && len(c.unacked) == 0
	c.mu.Unlock()
	if over {
		c.finish(nil)
	}
	return nil
}

// SetReadDeadline sets when a waiting Read gives up.
func (c *Conn) SetReadDeadline(t time.Time) error {
	c.mu.Lock()
	c.rdl = t
	c.wakeLocked()
	c.mu.Unlock()
	return nil
}

// SetWriteDeadline sets when a waiting Write gives up.
func (c *Conn) SetWriteDeadline(t time.Time) error {
	c.mu.Lock()
	c.wdl = t
	c.wakeLocked()
	c.mu.Unlock()
	return nil
}

// SetDeadline sets both deadlines.
func (c *Conn) SetDeadline(t time.Time) error {
	_ = c.SetReadDeadline(t)
	return c.SetWriteDeadline(t)
}

func writeFrame(w io.Writer, typ byte, payload []byte) error {
	b := make([]byte, 0, 1+binary.MaxVarintLen64+len(payload))
	b = append(b, typ)
	b = binary.AppendUvarint(b, uint64(len(payload)))
	b = append(b, payload...)
	_, err := w.Write(b)
	return err
}

func readFrame(br *bufio.Reader, buf []byte) (byte, []byte, error) {
	typ, err := br.ReadByte()
	if err != nil {
		return 0, nil, err
	}
	n, err := binary.ReadUvarint(br)
	if err != nil {
		return 0, nil, err
	}
	if n > maxFrame {
		return 0, nil, errFrame
	}
	p := buf[:n]
	if _, err := io.ReadFull(br, p); err != nil {
		return 0, nil, err
	}
	return typ, p, nil
}

// ReadAck reads the first frame of a resumed carrier, the peer's count of
// bytes received, without reading past it. A client calls it before Attach.
func ReadAck(r io.Reader) (uint64, error) {
	var one [1]byte
	if _, err := io.ReadFull(r, one[:]); err != nil {
		return 0, err
	}
	if one[0] != frameAck {
		return 0, errFrame
	}
	br := byteReader{r}
	n, err := binary.ReadUvarint(br)
	if err != nil || n > binary.MaxVarintLen64 {
		return 0, errFrame
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(r, body); err != nil {
		return 0, err
	}
	v, k := binary.Uvarint(body)
	if k <= 0 {
		return 0, errFrame
	}
	return v, nil
}

type byteReader struct{ r io.Reader }

func (b byteReader) ReadByte() (byte, error) {
	var one [1]byte
	_, err := io.ReadFull(b.r, one[:])
	return one[0], err
}
