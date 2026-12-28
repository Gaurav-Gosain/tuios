package session

import (
	"context"
	"errors"
	"sync"
	"time"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/transport"
)

// HeartbeatInterval is how often each side pings on the control stream. QUIC
// keeps the path alive on its own; the app ping proves the peer's session
// code still runs, and measures the round trip on every carrier.
const HeartbeatInterval = 15 * time.Second

// HeartbeatMisses is how many intervals may pass with no frame from the peer
// before the link counts as dead.
const HeartbeatMisses = 2

// ErrPeerSilent reports a control stream that heard nothing for
// HeartbeatMisses intervals.
var ErrPeerSilent = errors.New("trp: the peer stopped answering")

// Frame is one frame received on the control stream. Body is a copy.
type Frame struct {
	Type frame.Type
	Body []byte
}

// Control runs the control stream of a session. It answers and sends pings,
// serialises writes, and hands every other frame to Recv.
type Control struct {
	st       transport.Stream
	r        *frame.Reader
	interval time.Duration

	wmu sync.Mutex
	w   *frame.Writer

	in   chan Frame
	done chan struct{}
	once sync.Once
	err  error

	mu       sync.Mutex
	lastRecv time.Time
	pingSeq  uint64
	rtt      time.Duration
	rest     bool
	turned   chan struct{}
}

// NewControl takes over a session's control stream. interval 0 means
// HeartbeatInterval.
func NewControl(st transport.Stream, r *frame.Reader, w *frame.Writer, interval time.Duration) *Control {
	if interval <= 0 {
		interval = HeartbeatInterval
	}
	c := &Control{st: st, r: r, w: w, interval: interval, in: make(chan Frame, 64), done: make(chan struct{}), turned: make(chan struct{}, 1), lastRecv: time.Now()}
	go c.readLoop()
	go c.beat()
	return c
}

// ClientControl takes over the control stream of a client session.
func ClientControl(s *ClientSession, interval time.Duration) *Control {
	return NewControl(s.Control, s.Reader, s.Writer, interval)
}

// ServerControl takes over the control stream of a server session.
func ServerControl(s *ServerSession, interval time.Duration) *Control {
	return NewControl(s.Control, s.Reader, s.Writer, interval)
}

// Send writes one frame.
func (c *Control) Send(t frame.Type, body []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	select {
	case <-c.done:
		return c.Err()
	default:
	}
	return c.w.WriteFrame(t, body)
}

// Recv waits for the next frame that is not a heartbeat.
func (c *Control) Recv(ctx context.Context) (Frame, error) {
	select {
	case f := <-c.in:
		return f, nil
	case <-ctx.Done():
		return Frame{}, ctx.Err()
	case <-c.done:
		select {
		case f := <-c.in:
			return f, nil
		default:
		}
		return Frame{}, c.Err()
	}
}

// Done is closed when the control stream ends or the peer goes silent.
func (c *Control) Done() <-chan struct{} { return c.done }

// Err is why the control stream ended.
func (c *Control) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// RTT is the round trip time of the last answered ping.
func (c *Control) RTT() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.rtt
}

// Rest makes the pings slow for a program that nobody looks at. A session at
// rest pings each HeartbeatInterval at most, and only when the peer sent
// nothing in that time. When the rest ends, it pings at once and gives the peer
// the usual time to answer.
func (c *Control) Rest(on bool) {
	c.mu.Lock()
	turn := c.rest != on
	if c.rest = on; turn && !on {
		c.lastRecv = time.Now()
	}
	c.mu.Unlock()
	if turn {
		select {
		case c.turned <- struct{}{}:
		default:
		}
	}
}

func (c *Control) pace() (interval time.Duration, rest bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.rest {
		return max(c.interval, HeartbeatInterval), true
	}
	return c.interval, false
}

// Close ends the control stream.
func (c *Control) Close() error {
	c.stop(transport.ErrClosed)
	return c.st.Close()
}

func (c *Control) stop(err error) {
	c.once.Do(func() {
		c.mu.Lock()
		c.err = err
		c.mu.Unlock()
		close(c.done)
		_ = c.st.SetReadDeadline(time.Now())
		_ = c.st.SetWriteDeadline(time.Now())
	})
}

func (c *Control) readLoop() {
	for {
		f, err := c.r.Next()
		if err != nil {
			c.stop(err)
			return
		}
		c.mu.Lock()
		c.lastRecv = time.Now()
		c.mu.Unlock()
		switch f.Type {
		case frame.TypePing:
			var p Ping
			if p.Decode(f.Body) != nil {
				c.stop(ErrProtocol)
				return
			}
			if err := c.Send(frame.TypePong, p.Append(nil)); err != nil {
				c.stop(err)
				return
			}
		case frame.TypePong:
			var p Ping
			if p.Decode(f.Body) != nil {
				c.stop(ErrProtocol)
				return
			}
			c.mu.Lock()
			if p.Seq == c.pingSeq {
				c.rtt = time.Duration(uint64(time.Now().UnixNano()) - p.Time)
			}
			c.mu.Unlock()
		default:
			select {
			case c.in <- Frame{Type: f.Type, Body: append([]byte(nil), f.Body...)}:
			case <-c.done:
				return
			}
		}
	}
}

func (c *Control) beat() {
	t := time.NewTicker(c.interval)
	defer t.Stop()
	for {
		select {
		case <-c.done:
			return
		case <-t.C:
		case <-c.turned:
			every, _ := c.pace()
			t.Reset(every)
		}
		every, rest := c.pace()
		c.mu.Lock()
		silent := time.Since(c.lastRecv)
		if rest && silent < every {
			c.mu.Unlock()
			continue
		}
		c.pingSeq++
		p := Ping{Seq: c.pingSeq, Time: uint64(time.Now().UnixNano())}
		c.mu.Unlock()
		if silent > time.Duration(HeartbeatMisses)*every {
			c.stop(ErrPeerSilent)
			return
		}
		go func() { _ = c.Send(frame.TypePing, p.Append(nil)) }()
	}
}
