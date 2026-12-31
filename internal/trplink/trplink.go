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
	"sync/atomic"
	"time"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/msg"
	"tuios.dev/trp/transport"

	"github.com/Gaurav-Gosain/tuios/internal/invisible"
)

// MaxPart is the most bytes of a message that one Attach frame carries.
const MaxPart = 1000 << 10

// CapHostAttach is the cap of a host link that may open attach streams. A
// hub with it attaches a session on the host the way tuios connect does, so
// images go by hash and keys are predicted. The StreamOpen of such an attach
// says in link what the hub says about the connection, and the server attaches
// over the link sockets of its daemon. Bit 17 was the same without link: the
// server then attached as a local client, so no peer may use it again.
const CapHostAttach uint64 = 1 << 18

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

// Budget is a byte limit that several outboxes share, such as all the
// attaches of one SSH key on a server.
type Budget struct {
	mu    sync.Mutex
	used  int
	limit int
}

// NewBudget allows up to limit bytes in all.
func NewBudget(limit int) *Budget { return &Budget{limit: limit} }

// Take reserves n bytes, or reports false when they do not fit.
func (b *Budget) Take(n int) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.used+n > b.limit {
		return false
	}
	b.used += n
	return true
}

// TakeSpare reserves n bytes, or reports false when less than a quarter of
// the budget would be free after it. It is for bytes the holder can do
// without, such as kept images, so that they never take the room the attach
// itself needs.
func (b *Budget) TakeSpare(n int) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.used+n > b.limit-b.limit/4 {
		return false
	}
	b.used += n
	return true
}

// Used is how many bytes are reserved.
func (b *Budget) Used() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.used
}

// Release gives back n bytes.
func (b *Budget) Release(n int) {
	b.mu.Lock()
	b.used -= n
	b.mu.Unlock()
}

// Outbox keeps the frames one side sent until the peer acknowledges them.
type Outbox struct {
	mu     sync.Mutex
	next   uint64
	acked  uint64
	held   []msg.Attach
	bytes  int
	limit  int
	budget *Budget
	notify chan struct{}
	err    error
}

// NewOutbox keeps up to limit unacknowledged bytes.
func NewOutbox(limit int) *Outbox {
	return &Outbox{next: 1, limit: limit, notify: make(chan struct{})}
}

// NewSharedOutbox is NewOutbox whose bytes also count against b. The
// outbox fails with ErrOutboxFull when b has no room, and gives its bytes
// back to b when it is acknowledged or closed.
func NewSharedOutbox(limit int, b *Budget) *Outbox {
	o := NewOutbox(limit)
	o.budget = b
	return o
}

// Add splits m into frames and keeps them until they are acknowledged.
func (o *Outbox) Add(m Message) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.err != nil {
		return o.err
	}
	data := m.Data
	if o.budget != nil && !o.budget.Take(len(data)) {
		o.err = ErrOutboxFull
		close(o.notify)
		o.notify = make(chan struct{})
		return o.err
	}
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
	freed := 0
	for i < len(o.held) && o.held[i].Seq <= seq {
		freed += len(o.held[i].Data)
		i++
	}
	o.bytes -= freed
	clear(o.held[:i])
	o.held = o.held[i:]
	if o.budget != nil {
		o.budget.Release(freed)
	}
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
	if o.budget != nil {
		o.budget.Release(o.bytes)
		o.bytes = 0
		o.held = nil
	}
}

// Acked is the highest seq the peer acknowledged.
func (o *Outbox) Acked() uint64 {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.acked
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
	delivery chan struct{}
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

const (
	ackEvery  = 100 * time.Millisecond
	ackIdle   = time.Second
	ackFrames = 8
)

// Run carries the attach on st until st or ctx ends. Each side first sends
// the highest seq it got, then every frame of out after the seq the peer
// got, then new frames as they come. deliver gets each whole message from the
// peer, in order. A peer that refuses the attach stops reading before its
// reason is here, so a write that the peer cut waits for that reason.
func Run(ctx context.Context, st transport.Stream, out *Outbox, in *Inbox, deliver func(Message) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(ctx, func() {
		_ = st.SetReadDeadline(time.Now())
		_ = st.SetWriteDeadline(time.Now())
	})
	defer stop()
	var wmu sync.Mutex
	var acked atomic.Uint64
	w := frame.NewWriter(st)
	send := func(f *msg.Attach) error {
		wmu.Lock()
		defer wmu.Unlock()
		f.Ack = in.Received()
		if err := w.WriteFrame(frame.TypeAttach, f.AppendProto(nil)); err != nil {
			return err
		}
		acked.Store(f.Ack)
		return nil
	}
	in.mu.Lock()
	if in.delivery == nil {
		in.delivery = make(chan struct{}, 1)
	}
	gate := in.delivery
	in.mu.Unlock()
	got := make(chan struct{}, 1)
	r := frame.NewReader(st)
	errc := make(chan error, 3)
	readc := make(chan error, 1)
	if err := send(&msg.Attach{}); errors.Is(err, transport.ErrStreamReset) {
		errc <- err
	} else if err != nil {
		return err
	}
	go func() { errc <- writeLoop(ctx, out, out.Acked(), send) }()
	go func() { errc <- ackLoop(ctx, in, &acked, got, send) }()
	go func() {
		for {
			f, err := readAttach(r)
			if err != nil {
				readc <- err
				return
			}
			out.Ack(f.Ack)
			if f.Seq == 0 {
				continue
			}
			select {
			case gate <- struct{}{}:
			case <-ctx.Done():
				readc <- ctx.Err()
				return
			}
			m, whole, err := in.take(f)
			if err == nil {
				select {
				case got <- struct{}{}:
				default:
				}
				if whole {
					err = deliver(m)
				}
			}
			<-gate
			if err != nil {
				readc <- err
				return
			}
		}
	}()
	select {
	case err := <-readc:
		return err
	case err := <-errc:
		if errors.Is(err, transport.ErrStreamReset) {
			select {
			case err := <-readc:
				return err
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return err
	}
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

func (e *PeerError) Error() string {
	if s := CleanReason(e.Message); s != "" {
		return s
	}
	return ReasonAttachEnd
}

func readAttach(r *frame.Reader) (*msg.Attach, error) {
	for {
		f, err := r.Next()
		if err != nil {
			return nil, err
		}
		if f.Type == frame.TypeError {
			var e msg.Error
			_ = e.Unmarshal(f.Body)
			return nil, &PeerError{Message: invisible.OneLine(e.Message)}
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

func ackLoop(ctx context.Context, in *Inbox, acked *atomic.Uint64, got <-chan struct{}, send func(*msg.Attach) error) error {
	t := time.NewTimer(ackEvery)
	t.Stop()
	defer t.Stop()
	var since time.Time
	for {
		n := in.Received()
		if n == acked.Load() {
			since = time.Time{}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-got:
			}
			continue
		}
		if since.IsZero() {
			since = time.Now()
		}
		due := since.Add(ackIdle)
		if n-acked.Load() >= ackFrames {
			due = since.Add(ackEvery)
		}
		t.Reset(time.Until(due))
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-got:
			t.Stop()
			continue
		case <-t.C:
		}
		if in.Received() != acked.Load() {
			if err := send(&msg.Attach{}); err != nil {
				return err
			}
		}
		since = time.Time{}
	}
}
