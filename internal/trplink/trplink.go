// Package trplink carries the attach protocol of tuios on a TRP attach
// stream. Each side keeps the messages it sent in an Outbox until the peer
// acknowledges them, and puts the parts it gets back together in an Inbox.
// Both outlive a connection, so the attach of a session goes on after a
// resume with no lost and no repeated message.
package trplink

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/msg"
	"tuios.dev/trp/transport"
)

// MaxPart is the most bytes of a message that one Attach frame carries.
const MaxPart = 1000 << 10

// ErrOutboxFull reports more unacknowledged bytes than the outbox may keep.
// The attach cannot go on without a gap, so it ends.
var ErrOutboxFull = errors.New("trp: the peer did not acknowledge the attach in time")

// ErrBadSeq reports an Attach frame that skips a seq.
var ErrBadSeq = errors.New("trp: an attach frame skips a seq")

// Message is one whole attach protocol message, with the pane order it
// carries.
type Message struct {
	Data    []byte
	Pane    string
	PaneSeq uint64
}

// Outbox keeps the frames one side sent until the peer acknowledges them.
type Outbox struct {
	mu     sync.Mutex
	next   uint64
	acked  uint64
	held   []msg.Attach
	bytes  int
	limit  int
	notify chan struct{}
	err    error
}

// NewOutbox keeps up to limit unacknowledged bytes.
func NewOutbox(limit int) *Outbox {
	return &Outbox{next: 1, limit: limit, notify: make(chan struct{})}
}

// Add splits m into frames and keeps them until they are acknowledged.
func (o *Outbox) Add(m Message) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.err != nil {
		return o.err
	}
	data := m.Data
	for {
		n := min(len(data), MaxPart)
		f := msg.Attach{Seq: o.next, Data: append([]byte(nil), data[:n]...), More: n < len(data), Pane: m.Pane, PaneSeq: m.PaneSeq}
		o.next++
		o.held = append(o.held, f)
		o.bytes += n
		data = data[n:]
		if len(data) == 0 {
			break
		}
	}
	if o.bytes > o.limit {
		o.err = ErrOutboxFull
	}
	close(o.notify)
	o.notify = make(chan struct{})
	return o.err
}

// Ack drops the frames up to seq.
func (o *Outbox) Ack(seq uint64) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if seq <= o.acked {
		return
	}
	o.acked = seq
	i := 0
	for i < len(o.held) && o.held[i].Seq <= seq {
		o.bytes -= len(o.held[i].Data)
		i++
	}
	o.held = o.held[i:]
}

// Close ends the outbox with err. A Run on it returns err.
func (o *Outbox) Close(err error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.err == nil {
		o.err = err
		close(o.notify)
		o.notify = make(chan struct{})
	}
}

// Pending is the count of frames the peer has not acknowledged.
func (o *Outbox) Pending() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.held)
}

func (o *Outbox) after(seq uint64) ([]msg.Attach, <-chan struct{}, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	var out []msg.Attach
	for _, f := range o.held {
		if f.Seq > seq {
			out = append(out, f)
		}
	}
	return out, o.notify, o.err
}

// Inbox counts the frames one side got and puts the parts of each message
// back together.
type Inbox struct {
	mu       sync.Mutex
	received uint64
	part     []byte
}

// Received is the highest seq taken.
func (in *Inbox) Received() uint64 {
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.received
}

func (in *Inbox) take(f *msg.Attach) (Message, bool, error) {
	in.mu.Lock()
	defer in.mu.Unlock()
	switch {
	case f.Seq <= in.received:
		return Message{}, false, nil
	case f.Seq != in.received+1:
		return Message{}, false, ErrBadSeq
	}
	in.received = f.Seq
	in.part = append(in.part, f.Data...)
	if f.More {
		return Message{}, false, nil
	}
	m := Message{Data: in.part, Pane: f.Pane, PaneSeq: f.PaneSeq}
	in.part = nil
	return m, true, nil
}

const ackEvery = 100 * time.Millisecond

// Run carries the attach on st until st or ctx ends. Each side first sends
// the highest seq it got, then every frame of out after the seq the peer
// got, then new frames as they come. deliver gets each whole message from the
// peer, in order.
func Run(ctx context.Context, st transport.Stream, out *Outbox, in *Inbox, deliver func(Message) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(ctx, func() {
		_ = st.SetReadDeadline(time.Now())
		_ = st.SetWriteDeadline(time.Now())
	})
	defer stop()
	var wmu sync.Mutex
	w := frame.NewWriter(st)
	send := func(f *msg.Attach) error {
		wmu.Lock()
		defer wmu.Unlock()
		f.Ack = in.Received()
		return w.WriteFrame(frame.TypeAttach, f.AppendProto(nil))
	}
	if err := send(&msg.Attach{}); err != nil {
		return err
	}
	r := frame.NewReader(st)
	first, err := readAttach(r)
	if err != nil {
		return err
	}
	out.Ack(first.Ack)
	errc := make(chan error, 3)
	go func() { errc <- writeLoop(ctx, out, first.Ack, send) }()
	go func() { errc <- ackLoop(ctx, in, send) }()
	go func() {
		for {
			f, err := readAttach(r)
			if err != nil {
				errc <- err
				return
			}
			out.Ack(f.Ack)
			if f.Seq == 0 {
				continue
			}
			m, whole, err := in.take(f)
			if err != nil {
				errc <- err
				return
			}
			if whole {
				if err := deliver(m); err != nil {
					errc <- err
					return
				}
			}
		}
	}()
	return <-errc
}

// PaneKey is the pane name a client puts in Hello.panes for the output of
// pane in the attach with id, since one session can hold more than one
// attach. The server opens the pane-output stream of an attach with the
// attach id in StreamOpen.transfer.
func PaneKey(id uint64, pane string) string {
	return strconv.FormatUint(id, 16) + ":" + pane
}

// SplitPaneKey splits a key that PaneKey made.
func SplitPaneKey(key string) (id uint64, pane string, ok bool) {
	i := strings.IndexByte(key, ':')
	if i <= 0 {
		return 0, "", false
	}
	id, err := strconv.ParseUint(key[:i], 16, 64)
	if err != nil {
		return 0, "", false
	}
	return id, key[i+1:], true
}

// PeerError is the reason the peer gave when it ended the attach.
type PeerError struct{ Message string }

func (e *PeerError) Error() string { return e.Message }

func readAttach(r *frame.Reader) (*msg.Attach, error) {
	for {
		f, err := r.Next()
		if err != nil {
			return nil, err
		}
		if f.Type == frame.TypeError {
			var e msg.Error
			_ = e.Unmarshal(f.Body)
			return nil, &PeerError{Message: e.Message}
		}
		if f.Type != frame.TypeAttach {
			continue
		}
		var a msg.Attach
		if err := a.Unmarshal(f.Body); err != nil {
			return nil, err
		}
		return &a, nil
	}
}

func writeLoop(ctx context.Context, out *Outbox, sent uint64, send func(*msg.Attach) error) error {
	for {
		frames, notify, err := out.after(sent)
		for i := range frames {
			if err := send(&frames[i]); err != nil {
				return err
			}
			sent = frames[i].Seq
		}
		if err != nil && len(frames) == 0 {
			return err
		}
		if len(frames) > 0 {
			continue
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-notify:
		}
	}
}

func ackLoop(ctx context.Context, in *Inbox, send func(*msg.Attach) error) error {
	t := time.NewTicker(ackEvery)
	defer t.Stop()
	acked := in.Received()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
		if got := in.Received(); got != acked {
			if err := send(&msg.Attach{}); err != nil {
				return err
			}
			acked = got
		}
	}
}
