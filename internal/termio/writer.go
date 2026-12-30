package termio

import (
	"io"
	"os"
	"sync"

	"github.com/charmbracelet/x/term"
)

var maxPending = 4 << 20

type writer struct {
	out     io.Writer
	wmu     sync.Mutex
	mu      sync.Mutex
	pending []byte
	queries int
	queued  bool
	writing bool
	ready   chan<- struct{}
	stopped bool
	wake    chan struct{}
	quit    chan struct{}
	done    chan struct{}
}

func newWriter(out io.Writer) *writer {
	w := &writer{out: out, wake: make(chan struct{}, 1), quit: make(chan struct{}), done: make(chan struct{})}
	go w.loop()
	return w
}

func (w *writer) enqueue(b []byte, query, replace bool) int {
	w.mu.Lock()
	if w.stopped {
		w.mu.Unlock()
		return 0
	}
	dropped := 0
	if replace {
		dropped, w.queries = w.queries, 0
		w.pending = nil
	}
	w.pending = append(w.pending, b...)
	if query {
		w.queries++
	}
	w.queued = true
	w.mu.Unlock()
	select {
	case w.wake <- struct{}{}:
	default:
	}
	return dropped
}

// ReadyForReply reports whether the previous frame has reached the terminal
// writer. If bytes are pending or in flight, notify the client after the last
// write. The client checks the deadline again when it receives the signal.
func (s *Screen) ReadyForReply(wake chan<- struct{}) bool {
	w := s.out
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.queued || w.writing {
		w.ready = wake
		return false
	}
	return true
}

func (w *writer) over(n int) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.pending) > 0 && len(w.pending)+n > maxPending
}

func (w *writer) loop() {
	defer close(w.done)
	var buf []byte
	for {
		select {
		case <-w.wake:
			buf = w.drain(buf)
		case <-w.quit:
			w.drain(buf)
			return
		}
	}
}

func (w *writer) drain(buf []byte) []byte {
	w.wmu.Lock()
	defer w.wmu.Unlock()
	w.mu.Lock()
	if !w.queued {
		w.mu.Unlock()
		return buf
	}
	buf, w.pending = w.pending, buf[:0]
	w.queued = false
	w.queries = 0
	w.writing = true
	w.mu.Unlock()
	_, _ = w.out.Write(buf)
	w.mu.Lock()
	w.writing = false
	if !w.queued && w.ready != nil {
		select {
		case w.ready <- struct{}{}:
		default:
		}
		w.ready = nil
	}
	w.mu.Unlock()
	return buf
}

func (w *writer) flush() { w.drain(nil) }

func (w *writer) stop() {
	w.mu.Lock()
	if w.stopped {
		w.mu.Unlock()
		return
	}
	w.stopped = true
	w.mu.Unlock()
	close(w.quit)
	<-w.done
}

func (w *writer) writeNow(b []byte) {
	if len(b) == 0 {
		return
	}
	w.wmu.Lock()
	defer w.wmu.Unlock()
	_, _ = w.out.Write(b)
}

func makeRaw(f *os.File) (restore func()) {
	if f == nil || !term.IsTerminal(f.Fd()) {
		return func() {}
	}
	state, err := term.MakeRaw(f.Fd())
	if err != nil {
		return func() {}
	}
	return func() { _ = term.Restore(f.Fd(), state) }
}
