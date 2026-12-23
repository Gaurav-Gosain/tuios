package hostinput

import (
	"errors"
	"io"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/muesli/cancelreader"
)

// Reader reads a terminal through a Scanner and offers the result on a pipe,
// which Bubble Tea reads as its input. Bubble Tea can cancel a read of the
// pipe at once, as it can a read of the terminal.
type Reader struct {
	scan *Scanner
	open func() (io.Reader, error)
	file *os.File

	pr, pw *os.File
	data   chan chunk
	quit   chan struct{}
	done   chan struct{}

	mu      sync.Mutex
	src     io.Reader
	srcDone chan struct{}
	paused  bool
	closed  bool
	held    atomic.Bool
}

type chunk struct {
	b   []byte
	err error
}

// New starts a Reader on the terminal f. It reads f through a cancelable
// reader, so Pause can stop it while another program has the terminal.
func New(f *os.File, l Limits) (*Reader, error) {
	return start(func() (io.Reader, error) { return cancelreader.NewReader(f) }, f, l)
}

// NewPipe starts a Reader on r, the input of a terminal that is not this
// process's, such as an SSH channel. Pause does nothing on it.
func NewPipe(r io.Reader, l Limits) (*Reader, error) {
	return start(func() (io.Reader, error) { return r, nil }, nil, l)
}

func start(open func() (io.Reader, error), f *os.File, l Limits) (*Reader, error) {
	pr, pw, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	r := &Reader{scan: NewScanner(l), open: open, file: f, pr: pr, pw: pw,
		data: make(chan chunk), quit: make(chan struct{}), done: make(chan struct{})}
	if err := r.startSource(); err != nil {
		_ = pr.Close()
		_ = pw.Close()
		return nil, err
	}
	go r.pump()
	return r, nil
}

// File is the pipe end Bubble Tea reads.
func (r *Reader) File() *os.File { return r.pr }

// Source is the terminal the Reader reads, or nil for a pipe. A program that
// takes over the terminal gets it as its standard input.
func (r *Reader) Source() *os.File { return r.file }

// Pause stops reading the terminal, so a program that takes it over gets
// every key. What was read before goes on to Bubble Tea.
func (r *Reader) Pause() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.paused || r.closed || r.file == nil {
		return
	}
	r.paused = true
	if c, ok := r.src.(cancelreader.CancelReader); ok {
		c.Cancel()
	}
}

// Held reports whether part of a key sequence or a paste waits for its rest.
func (r *Reader) Held() bool { return r.held.Load() }

// Resume reads the terminal again after Pause.
func (r *Reader) Resume() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.paused || r.closed {
		return
	}
	r.paused = false
	prev := r.srcDone
	src, err := r.open()
	if err != nil {
		return
	}
	r.src = src
	r.srcDone = make(chan struct{})
	go func(done chan struct{}) {
		<-prev
		r.read(src, done)
	}(r.srcDone)
}

// Close stops the Reader and closes both ends of its pipe. Call it once the
// program that reads File has ended. When Close returns, the Reader no longer
// touches a terminal it reads, so the caller may close that terminal.
func (r *Reader) Close() {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	r.closed = true
	var srcDone chan struct{}
	if c, ok := r.src.(cancelreader.CancelReader); ok && c.Cancel() {
		srcDone = r.srcDone
	}
	r.mu.Unlock()
	close(r.quit)
	if srcDone != nil {
		<-srcDone
	}
	_ = r.pr.Close()
	<-r.done
	_ = r.pw.Close()
}

func (r *Reader) startSource() error {
	src, err := r.open()
	if err != nil {
		return err
	}
	r.src = src
	r.srcDone = make(chan struct{})
	go r.read(src, r.srcDone)
	return nil
}

func (r *Reader) read(src io.Reader, done chan struct{}) {
	defer close(done)
	if c, ok := src.(io.Closer); ok && r.file != nil {
		defer c.Close()
	}
	var bufs [2][4096]byte
	for i := 0; ; i ^= 1 {
		n, err := src.Read(bufs[i][:])
		if n > 0 {
			select {
			case r.data <- chunk{b: bufs[i][:n]}:
			case <-r.quit:
				return
			}
		}
		if err != nil {
			if errors.Is(err, cancelreader.ErrCanceled) {
				return
			}
			select {
			case r.data <- chunk{err: err}:
			case <-r.quit:
			}
			return
		}
	}
}

func (r *Reader) pump() {
	defer close(r.done)
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	var out []byte
	for {
		var tick <-chan time.Time
		at, held := r.scan.Deadline()
		r.held.Store(held)
		if held {
			timer.Reset(time.Until(at))
			tick = timer.C
		}
		out = out[:0]
		select {
		case <-r.quit:
			timer.Stop()
			return
		case c := <-r.data:
			if c.err != nil {
				out = r.scan.Flush(out)
				_, _ = r.pw.Write(out)
				_ = r.pw.Close()
				timer.Stop()
				return
			}
			out = r.scan.Feed(time.Now(), c.b, out)
		case now := <-tick:
			out = r.scan.Expire(now, out)
		}
		timer.Stop()
		if len(out) > 0 {
			if _, err := r.pw.Write(out); err != nil {
				return
			}
		}
		if cap(out) > 64<<10 {
			out = nil
		}
	}
}
