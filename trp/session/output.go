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
//
// The ring also keeps image references (AddRef) and marks (AddMark) by
// offset. They take no bytes in the ring, and each is dropped once the ring
// drops the bytes before it.
type OutputRing struct {
	mu    sync.Mutex
	buf   []byte
	size  int
	end   uint64
	ready chan struct{}
	refs  []ImageRef
	floor uint64
	// Dropped, when set, is called with each reference the ring drops, with
	// the ring locked.
	Dropped func(ImageRef)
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
	r.dropRefsLocked()
	close(r.ready)
	r.ready = make(chan struct{})
	r.mu.Unlock()
	return n, nil
}

// AddRef puts an image reference at the end of the ring. Its Seq is set to
// that offset.
func (r *OutputRing) AddRef(ref ImageRef) {
	r.mu.Lock()
	ref.Seq = r.end
	r.refs = append(r.refs, ref)
	close(r.ready)
	r.ready = make(chan struct{})
	r.mu.Unlock()
}

// AddMark puts a mark at the end of the ring and returns its offset. A pane
// output stream sends it as an empty PaneOutput frame at that offset. A
// client reads it with PaneOutput.Mark, in order with the bytes. A client that
// does not read marks skips the empty frame.
func (r *OutputRing) AddMark() uint64 {
	r.mu.Lock()
	at := r.end
	r.refs = append(r.refs, ImageRef{Seq: at, mark: true})
	close(r.ready)
	r.ready = make(chan struct{})
	r.mu.Unlock()
	return at
}

func (r *OutputRing) dropRefsLocked() {
	start := r.startLocked()
	n := 0
	for n < len(r.refs) && r.refs[n].Seq < start {
		if r.Dropped != nil && !r.refs[n].mark {
			r.Dropped(r.refs[n])
		}
		n++
	}
	if n > 0 {
		r.refs = append(r.refs[:0], r.refs[n:]...)
	}
}

func (r *OutputRing) readRefs(dst []byte, seq uint64, done int) ([]byte, uint64, []ImageRef, <-chan struct{}) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if start := r.startLocked(); seq < start {
		seq, done = start, 0
	}
	seq = min(seq, r.end)
	var refs []ImageRef
	stop := r.end
	at := 0
	for _, ref := range r.refs {
		if ref.Seq == seq {
			if at >= done {
				refs = append(refs, ref)
			}
			at++
		} else if ref.Seq > seq {
			stop = ref.Seq
			break
		}
	}
	n := int(min(uint64(cap(dst)), stop-seq))
	dst = dst[:0]
	for len(dst) < n {
		o := int((seq + uint64(len(dst))) % uint64(r.size))
		take := min(n-len(dst), r.size-o)
		dst = append(dst, r.buf[o:o+take]...)
	}
	return dst, seq, refs, r.ready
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
		return r.floor
	}
	return max(r.floor, r.end-uint64(r.size))
}

// DropOldestImage drops the output up to and including the byte after the
// oldest image reference, and the reference with it, so the server can free
// the image. A client that has not read that far resumes from a snapshot, as
// after any output the ring dropped. It returns false when no reference has
// output after it.
//
// The bytes an image takes are not in the ring, so a program that writes
// images and little text, such as chafa playing a GIF, keeps every image
// referenced while the ring still holds its few bytes. A server that holds
// images up to a budget drops the oldest this way before it gives up on a new
// one.
func (r *OutputRing) DropOldestImage() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, ref := range r.refs {
		if ref.mark {
			continue
		}
		if ref.Seq >= r.end {
			return false
		}
		r.floor = max(r.floor, ref.Seq+1)
		r.dropRefsLocked()
		return true
	}
	return false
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
	return ServePaneOutputRefs(ctx, st, PaneOutputServe{Pane: pane, Ring: ring, Seq: seq, Replay: replay})
}

// PaneOutputServe holds what ServePaneOutputRefs serves.
type PaneOutputServe struct {
	Pane   string
	Ring   *OutputRing
	Seq    uint64
	Replay []byte
	// Ref, when set, is called with each image reference of the ring before
	// it goes on the stream, so the server can send the image bytes the
	// client does not hold.
	Ref func(ImageRef)
	// Image, when set, is called in place of Ref and returns the reference
	// that goes on the stream. It may block, which holds the stream at the
	// reference until the server has sent the image bytes, and it may name a
	// later image that draws over this one, so a client that cannot keep up
	// skips frames in place of falling behind. A zero ImageRef omits an
	// unavailable image without delaying the output after it.
	Image func(ImageRef) ImageRef
	// InputAck, when set, is called before each PaneOutput frame. When it
	// returns true, an InputAck with that seq goes on the stream in the same
	// write as the frame (caps bit 2).
	InputAck func() (uint64, bool)
}

// ServePaneOutputRefs is ServePaneOutputReplay that also sends the image
// references of the ring, each as an ImageRef frame between the PaneOutput
// frames at its offset.
func ServePaneOutputRefs(ctx context.Context, st transport.Stream, s PaneOutputServe) error {
	w := frame.NewWriter(st)
	buf := make([]byte, 0, outputChunk)
	data, at, refs, ready := s.Ring.readRefs(buf, s.Seq, 0)
	if at != s.Seq && len(s.Replay) > 0 {
		return ErrOutputOverrun
	}
	hdr := PaneOutputHeader{Pane: s.Pane, Seq: at, Gap: at != s.Seq}
	if at == s.Seq && len(s.Replay) <= frame.MaxSize-len(s.Pane)-32 {
		hdr.Replay = s.Replay
	}
	if err := w.WriteFrame(frame.TypePaneOutputHeader, hdr.Append(nil)); err != nil {
		return err
	}
	done := 0
	first := true
	for {
		for _, ref := range refs {
			if ref.mark {
				if !first {
					if err := w.WriteFrame(frame.TypePaneOutput, nil); err != nil {
						return err
					}
				}
				done++
				continue
			}
			if s.Image != nil {
				ref = s.Image(ref)
				if len(ref.Hash) == 0 {
					done++
					continue
				}
			} else if s.Ref != nil {
				s.Ref(ref)
			}
			if err := w.WriteFrame(frame.TypeImageRef, ref.Append(nil)); err != nil {
				return err
			}
			done++
		}
		first = false
		if len(data) > 0 {
			if err := writeOutput(st, w, s.InputAck, data); err != nil {
				return err
			}
			at += uint64(len(data))
			done = 0
		} else if len(refs) == 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-ready:
			}
		}
		var next uint64
		data, next, refs, ready = s.Ring.readRefs(buf, at, done)
		if next != at {
			return ErrOutputOverrun
		}
	}
}

func writeOutput(st transport.Stream, w *frame.Writer, ack func() (uint64, bool), data []byte) error {
	if ack != nil {
		if seq, ok := ack(); ok {
			b, err := frame.Append(nil, frame.TypeInputAck, (&InputAck{Seq: seq}).Append(nil))
			if err == nil {
				b, err = frame.Append(b, frame.TypePaneOutput, data)
			}
			if err != nil {
				return err
			}
			_, err = st.Write(b)
			return err
		}
	}
	return w.WriteFrame(frame.TypePaneOutput, data)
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
	// Ref, when set, is called with each image reference, when Seq is the
	// offset of the reference. Read returns no bytes past a reference before
	// it calls Ref.
	Ref func(ImageRef)
	// InputAck, when set, is called with the seq of each InputAck on the
	// stream (caps bit 2).
	InputAck func(uint64)
	// Mark, when set, is called with the offset of each mark (an empty
	// PaneOutput frame, see OutputRing.AddMark), when Seq is that offset.
	Mark func(uint64)
	buf  []byte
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
		if f.Type == frame.TypeImageRef && p.Ref != nil {
			var ref ImageRef
			if ref.Decode(f.Body) != nil {
				return 0, ErrProtocol
			}
			p.Ref(ref)
			continue
		}
		if f.Type == frame.TypeInputAck && p.InputAck != nil {
			var a InputAck
			if a.Decode(f.Body) != nil {
				return 0, ErrProtocol
			}
			p.InputAck(a.Seq)
			continue
		}
		if f.Type != frame.TypePaneOutput {
			continue
		}
		if len(f.Body) == 0 {
			if p.Mark != nil {
				p.Mark(p.Seq)
			}
			continue
		}
		p.buf = append(p.buf[:0], f.Body...)
	}
	n := copy(b, p.buf)
	p.buf = p.buf[n:]
	p.Seq += uint64(n)
	return n, nil
}
