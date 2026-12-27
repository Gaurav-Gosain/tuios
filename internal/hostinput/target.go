package hostinput

import (
	"bytes"
	"fmt"
	"sync"
	"time"
)

// Target identifies the destination in the frame a client wrote. It also
// travels in window state across exec. Older builds omit PTY.
type Target struct {
	Host    string `json:"host,omitempty"`
	Session string `json:"session,omitempty"`
	Pane    string `json:"pane,omitempty"`
	Reply   string `json:"reply,omitempty"`
	PTY     string `json:"pty,omitempty"`
	Sidebar bool   `json:"sidebar,omitempty"`
}

type boundary struct {
	end    int
	target *Target
}

type targets struct {
	mu     sync.Mutex
	drawn  *Target
	queued []boundary
	read   int
	next   int
	marks  []boundary
}

// Drawn runs after a frame write. Bytes already waiting in the terminal
// (including during takeover) still belong to the preceding frame.
func (r *Reader) Drawn(t Target) {
	s := &r.targets
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.drawn != nil {
		if *s.drawn == t {
			return
		}
		if r.file != nil {
			end := s.read + waiting(r.file)
			if end > s.read && (len(s.queued) == 0 || end > s.queued[len(s.queued)-1].end) {
				s.queued = append(s.queued, boundary{end, s.drawn})
			}
		}
	}
	if s.drawn == nil {
		r.initial = &t
	}
	s.drawn = &t
}

// TargetRest identifies a partial sequence inherited from the previous reader.
func (r *Reader) TargetRest(t *Target) { r.partial.Store(t) }

func (r *Reader) Visible() *Target {
	s := &r.targets
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.drawn
}

func (s *targets) take(n int) (*Target, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.drawn
	if len(s.queued) > 0 {
		b := s.queued[0]
		t = b.target
		n = min(n, b.end-s.read)
		if n == b.end-s.read {
			s.queued = s.queued[1:]
		}
	}
	s.read += n
	return t, n
}

// Like the drain report, a route change travels through the decoder in
// order. Only the local pipe carries it. No marker is needed per key.
func (s *targets) mark(t *Target, out []byte) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.next = (s.next + 1) % drainMarks
	mode := drainMark + drainMarks + s.next
	s.marks = append(s.marks, boundary{mode, t})
	return fmt.Appendf(out, "\x1b[?%d;0$y", mode)
}

func (r *Reader) TakeTarget(mode int) *Target {
	s := &r.targets
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.marks) == 0 || s.marks[0].end != mode {
		return nil
	}
	t := s.marks[0].target
	s.marks = s.marks[1:]
	return t
}

// A split rune, escape sequence or bracketed paste belongs to its first
// byte. A key after the final byte can already belong to another frame.
func (r *Reader) feed(now time.Time, c chunk, out []byte) []byte {
	s := r.scan
	if r.route == nil && c.target != nil && c.target == r.initial {
		r.route = c.target
	}
	if c.target != nil && c.target != r.route {
		for len(c.b) > 0 && (s.inPaste || len(s.held) > 0) {
			n := 1
			if s.inPaste && len(s.held) == 0 {
				n = len(c.b)
				if i := bytes.Index(c.b, []byte(pasteEnd)); i >= 0 {
					n = i + len(pasteEnd)
				}
			}
			out = s.Feed(now, c.b[:n], out)
			c.b = c.b[n:]
		}
		if len(c.b) == 0 {
			return out
		}
		out = r.targets.mark(c.target, out)
		r.route = c.target
	}
	return s.Feed(now, c.b, out)
}
