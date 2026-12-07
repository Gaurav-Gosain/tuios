package session

import (
	"context"
	"errors"
	"sync"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/transport"
)

// OutputRing keeps the last bytes a pane wrote, by their offset in the pane's
// output since it started. A client that comes back after a lost link names
// the offset it holds, and the ring sends what it missed.
type OutputRing struct {
	mu    sync.Mutex
	buf   []byte
	size  int
	end   uint64
	ready chan struct{}
}

// NewOutputRing keeps up to size bytes. It allocates them as output
// arrives, so a quiet pane costs almost nothing.
func NewOutputRing(size int) *OutputRing {
	return &OutputRing{size: size, ready: make(chan struct{})}
}

const ringMinGrow = 4 << 10

func (r *OutputRing) growLocked(n int) {
	need := uint64(len(r.buf))
	if need >= uint64(r.size) || r.end+uint64(n) <= need {
		return
	}
	c := min(uint64(r.size), max(2*need, r.end+uint64(n), ringMinGrow))
	buf := make([]byte, c)
	copy(buf, r.buf)
	r.buf = buf
}

// Write appends pane output.
func (r *OutputRing) Write(p []byte) (int, error) {
	n := len(p)
	r.mu.Lock()
	if len(p) > r.size {
		r.end += uint64(len(p) - r.size)
		p = p[len(p)-r.size:]
	}
	r.growLocked(len(p))
	for len(p) > 0 {
		at := int(r.end % uint64(r.size))
		c := copy(r.buf[at:], p)
		r.end += uint64(c)
		p = p[c:]
	}
	close(r.ready)
	r.ready = make(chan struct{})
	r.mu.Unlock()
	return n, nil
}

// End is the offset after the last byte written.
func (r *OutputRing) End() uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.end
}

// Start is the offset of the oldest byte the ring still holds.
func (r *OutputRing) Start() uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.startLocked()
}

func (r *OutputRing) startLocked() uint64 {
	if r.end < uint64(r.size) {
		return 0
	}
	return r.end - uint64(r.size)
}

// ReadAt copies bytes from offset seq into dst. It returns the bytes, the
// offset they start at (later than seq when the ring dropped those bytes),
// and a channel that is closed when more bytes arrive.
func (r *OutputRing) ReadAt(dst []byte, seq uint64) ([]byte, uint64, <-chan struct{}) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if start := r.startLocked(); seq < start {
		seq = start
	}
	if seq > r.end {
		seq = r.end
	}
	n := int(min(uint64(cap(dst)), r.end-seq))
	dst = dst[:0]
	for len(dst) < n {
		at := int((seq + uint64(len(dst))) % uint64(r.size))
		take := min(n-len(dst), r.size-at)
		dst = append(dst, r.buf[at:at+take]...)
	}
	return dst, seq, r.ready
}

const outputChunk = 32 << 10

// ServePaneOutput sends a pane's output on st from offset seq, then follows
// new output until ctx ends or the stream fails. The first frame after
// StreamOpen is a PaneOutputHeader, with Gap set when the ring no longer
// holds seq.
func ServePaneOutput(ctx context.Context, st transport.Stream, pane string, ring *OutputRing, seq uint64) error {
	return ServePaneOutputReplay(ctx, st, pane, ring, seq, nil)
}

// ServePaneOutputReplay is ServePaneOutput with a replay in the header: the
// bytes that draw the screen of the pane at seq. The client hands them on
// before the output, so it needs none of the output before seq.
func ServePaneOutputReplay(ctx context.Context, st transport.Stream, pane string, ring *OutputRing, seq uint64, replay []byte) error {
	w := frame.NewWriter(st)
	buf := make([]byte, 0, outputChunk)
	data, at, ready := ring.ReadAt(buf, seq)
	hdr := PaneOutputHeader{Pane: pane, Seq: at, Gap: at != seq}
	if at == seq && len(replay) <= frame.MaxSize-len(pane)-32 {
		hdr.Replay = replay
	}
	if err := w.WriteFrame(frame.TypePaneOutputHeader, hdr.Append(nil)); err != nil {
		return err
	}
	for {
		if len(data) > 0 {
			if err := w.WriteFrame(frame.TypePaneOutput, data); err != nil {
				return err
			}
			at += uint64(len(data))
		} else {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-ready:
			}
		}
		var next uint64
		data, next, ready = ring.ReadAt(buf, at)
		if next != at {
			return ErrOutputOverrun
		}
	}
}

// ErrOutputOverrun reports a client that fell so far behind that the ring
// dropped bytes it had not sent yet. The client resumes from a snapshot.
var ErrOutputOverrun = errors.New("trp: the client fell behind the pane output ring")

// ErrOutputGap reports a resumed stream that starts later than the client
// asked: the bytes in between are gone, and the client needs a snapshot.
var ErrOutputGap = errors.New("trp: the server no longer holds the asked output")

// PaneOutput reads a pane output stream on the client and tracks the offset
// it holds, which is what the client puts in its next Hello.
type PaneOutput struct {
	r    *frame.Reader
	Pane string
	// Seq is the offset after the last byte Read returned.
	Seq uint64
	Gap bool
	// Replay draws the screen at the header offset, from the header.
	Replay []byte
	buf    []byte
}

// ReadPaneOutput reads the header of a pane output stream.
func ReadPaneOutput(st transport.Stream) (*PaneOutput, error) {
	r := frame.NewReader(st)
	f, err := r.Next()
	if err != nil {
		return nil, err
	}
	var h PaneOutputHeader
	if f.Type != frame.TypePaneOutputHeader || h.Decode(f.Body) != nil {
		return nil, ErrProtocol
	}
	return &PaneOutput{r: r, Pane: h.Pane, Seq: h.Seq, Gap: h.Gap, Replay: h.Replay}, nil
}

// Read returns pane output bytes.
func (p *PaneOutput) Read(b []byte) (int, error) {
	for len(p.buf) == 0 {
		f, err := p.r.Next()
		if err != nil {
			return 0, err
		}
		if f.Type != frame.TypePaneOutput {
			continue
		}
		p.buf = append(p.buf[:0], f.Body...)
	}
	n := copy(b, p.buf)
	p.buf = p.buf[n:]
	p.Seq += uint64(n)
	return n, nil
}
