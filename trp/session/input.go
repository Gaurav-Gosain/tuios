package session

import (
	"context"
	"errors"
	"sync"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/transport"
)

// InputLog is the client side of a pane's input. It numbers each input and
// keeps it until the server acknowledges it, so after a new connection the
// client sends again exactly what the server may not have written.
type InputLog struct {
	mu    sync.Mutex
	next  uint64
	acked uint64
	held  []Input
	bytes int
}

const (
	maxHeldInputs = 4096
	maxHeldBytes  = 4 << 20
)

// ErrInputFull reports an input that the log did not take, because the
// server has not acknowledged the inputs before it. The input has no seq and
// is not sent. The caller drops it, or tries again after an Ack.
var ErrInputFull = errors.New("trp: too much input waits for the server")

// NewInputLog starts at seq 1.
func NewInputLog() *InputLog { return &InputLog{next: 1} }

// Add numbers data and keeps it until acknowledged. It returns ErrInputFull
// and takes nothing when the log is full. A full log refuses the new input
// and keeps the old ones: the seqs of the held inputs have no hole, and a
// server ends a stream whose seq skips ahead. An empty log takes an input of
// any size.
func (l *InputLog) Add(data []byte) (Input, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if n := len(l.held); n >= maxHeldInputs || n > 0 && l.bytes+len(data) > maxHeldBytes {
		return Input{}, ErrInputFull
	}
	in := Input{Seq: l.next, Data: append([]byte(nil), data...)}
	l.next++
	l.held = append(l.held, in)
	l.bytes += len(data)
	return in, nil
}

// DiscardPending replaces unconfirmed input with empty frames. The receiver
// can advance past their sequence numbers whether or not it saw the originals.
func (l *InputLog) DiscardPending() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	had := l.bytes != 0
	for i := range l.held {
		l.held[i].Data = nil
	}
	l.bytes = 0
	return had
}

// Ack drops the inputs up to seq.
func (l *InputLog) Ack(seq uint64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if seq <= l.acked {
		return
	}
	l.acked = seq
	i := 0
	for i < len(l.held) && l.held[i].Seq <= seq {
		l.bytes -= len(l.held[i].Data)
		i++
	}
	l.held = l.held[i:]
}

// Acked is the highest seq the server acknowledged.
func (l *InputLog) Acked() uint64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.acked
}

// Last is the seq of the newest input, or 0 before the first.
func (l *InputLog) Last() uint64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.next - 1
}

// Unacked returns the inputs the server has not acknowledged, oldest first.
func (l *InputLog) Unacked() []Input {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]Input(nil), l.held...)
}

// InputSender sends a pane's input on one stream and reads the acks.
type InputSender struct {
	log  *InputLog
	mu   sync.Mutex
	w    *frame.Writer
	done chan struct{}
}

// ErrInputEnded reports a Send on a stream that the server ended. The
// input is in the log: send it again on a new stream.
var ErrInputEnded = errors.New("trp: the input stream ended")

// NewInputSender sends the log's unacked inputs on st at once, then reads
// acks into the log until the stream ends.
func NewInputSender(st transport.Stream, log *InputLog) (*InputSender, error) {
	s := &InputSender{log: log, w: frame.NewWriter(st), done: make(chan struct{})}
	for _, in := range log.Unacked() {
		if err := s.w.WriteFrame(frame.TypeInput, in.Append(nil)); err != nil {
			return nil, err
		}
	}
	go func() {
		defer close(s.done)
		r := frame.NewReader(st)
		for {
			f, err := r.Next()
			if err != nil {
				return
			}
			var a InputAck
			if f.Type == frame.TypeInputAck && a.Decode(f.Body) == nil {
				log.Ack(a.Seq)
			}
		}
	}()
	return s, nil
}

// Done is closed when the stream stops giving acks.
func (s *InputSender) Done() <-chan struct{} { return s.done }

// Send numbers data, keeps it in the log and sends it. It returns
// ErrInputFull, and the stream stays good, when the log does not take data.
func (s *InputSender) Send(data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	in, err := s.log.Add(data)
	if err != nil {
		return err
	}
	select {
	case <-s.done:
		return ErrInputEnded
	default:
	}
	return s.w.WriteFrame(frame.TypeInput, in.Append(nil))
}

// InputState is the server side of a pane's input in one session: the
// highest seq written to the pane. It outlives connections.
type InputState struct {
	mu      sync.Mutex
	applied uint64
}

// Applied is the highest seq written.
func (s *InputState) Applied() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.applied
}

// ServeInput reads inputs from st and passes each new one to write, in
// order. It drops an input whose seq it already wrote, and acks after each
// write. A seq that skips ahead is a protocol error: an input is never
// dropped silently.
func ServeInput(ctx context.Context, st transport.Stream, state *InputState, write func([]byte) error) error {
	r := frame.NewReader(st)
	w := frame.NewWriter(st)
	for {
		f, err := r.Next()
		if err != nil {
			return err
		}
		if f.Type != frame.TypeInput {
			continue
		}
		var in Input
		if in.Decode(f.Body) != nil {
			return ErrProtocol
		}
		state.mu.Lock()
		switch {
		case in.Seq <= state.applied:
			state.mu.Unlock()
		case in.Seq != state.applied+1:
			state.mu.Unlock()
			return ErrProtocol
		default:
			if err := write(in.Data); err != nil {
				state.mu.Unlock()
				return err
			}
			state.applied = in.Seq
			state.mu.Unlock()
		}
		ack := InputAck{Seq: state.Applied()}
		if err := w.WriteFrame(frame.TypeInputAck, ack.Append(nil)); err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
}
