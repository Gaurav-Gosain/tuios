package hostinput

import (
	"crypto/rand"
	"errors"
	"fmt"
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
	input  *pipeInput
	data   chan chunk
	quit   chan struct{}
	done   chan struct{}

	pasteMu    sync.Mutex
	pastes     map[string]string
	pasteBytes int

	mu        sync.Mutex
	src       io.Reader
	srcDone   chan struct{}
	first     chan struct{}
	source    int
	paused    bool
	closed    bool
	pasting   atomic.Bool
	finishing atomic.Bool
	rest      atomic.Pointer[[]byte]
}

type chunk struct {
	b      []byte
	err    error
	paused bool
	source int
}

const (
	drainMark  = 70_000_000
	drainMarks = 1_000_000
)

// New starts a Reader on the terminal f. It reads f through a cancelable
// reader, so Pause can stop it while another program has the terminal.
func New(f *os.File, l Limits) (*Reader, error) {
	return start(func() (io.Reader, error) { return openSource(f) }, f, l, false, nil)
}

// NewPaused opens the terminal without consuming any queued input. Resume
// starts the first read. rest is what the Reader before this one held, and
// comes ahead of what the terminal has.
func NewPaused(f *os.File, rest []byte, l Limits) (*Reader, error) {
	return start(func() (io.Reader, error) { return openSource(f) }, f, l, true, rest)
}

// NewPipe starts a Reader on r, the input of a terminal that is not this
// process's, such as an SSH channel. Pause does nothing on it.
func NewPipe(r io.Reader, l Limits) (*Reader, error) {
	return start(func() (io.Reader, error) { return r, nil }, nil, l, false, nil)
}

func start(open func() (io.Reader, error), f *os.File, l Limits, paused bool, rest []byte) (*Reader, error) {
	pr, pw, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	r := &Reader{scan: NewScanner(l), open: open, file: f, pr: pr, pw: pw, input: newPipeInput(pr),
		data: make(chan chunk), quit: make(chan struct{}), done: make(chan struct{})}
	r.scan.pasteToken = r.pasteToken
	if paused {
		r.paused = true
		r.first = make(chan struct{})
	}
	if err := r.startSource(rest); err != nil {
		_ = pr.Close()
		_ = pw.Close()
		return nil, err
	}
	go r.pump()
	return r, nil
}

// EnablePasteTokens lets the decoder see a short bracketed paste in place
// of a large one. The consumer must call ResolvePaste on each paste event.
func (r *Reader) EnablePasteTokens() {
	r.pasteMu.Lock()
	defer r.pasteMu.Unlock()
	if r.pastes == nil {
		r.pastes = make(map[string]string)
	}
}

func (r *Reader) pasteToken(text string) string {
	r.pasteMu.Lock()
	defer r.pasteMu.Unlock()
	if r.pastes == nil || r.pasteBytes+len(text) > 16<<20 {
		return text
	}
	token := rand.Text()
	r.pastes[token] = text
	r.pasteBytes += len(text)
	return token
}

// ResolvePaste consumes a token once. Ordinary pastes pass through unchanged.
func (r *Reader) ResolvePaste(content string) string {
	r.pasteMu.Lock()
	defer r.pasteMu.Unlock()
	if text, ok := r.pastes[content]; ok {
		delete(r.pastes, content)
		r.pasteBytes -= len(text)
		return text
	}
	return content
}

// File is the pipe end Bubble Tea reads.
func (r *Reader) File() *os.File { return r.pr }

// Source is the terminal the Reader reads, or nil for a pipe. A program that
// takes over the terminal gets it as its standard input.
func (r *Reader) Source() *os.File { return r.file }

// Pause stops reading the terminal, so a program that takes it over gets
// every key. What was read before goes on to Bubble Tea, and a mode report that
// Drained knows goes after it. The start of a key sequence, a character or a
// paste stays here: see Rest.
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

// PauseForQuit delivers held input before the pause marker. Unlike an
// upgrade, a quit has no next reader to receive Rest.
func (r *Reader) PauseForQuit() {
	r.finishing.Store(true)
	r.Pause()
}

// Pasting reports whether the Reader waits for the rest of a paste.
func (r *Reader) Pasting() bool { return r.pasting.Load() }

// Rest is what the Reader took from the terminal and did not pass on. Read it
// once Drained was true. A Resume goes on with it.
func (r *Reader) Rest() []byte {
	if rest := r.rest.Load(); rest != nil {
		return *rest
	}
	return nil
}

// Drained reports whether mode is the mode of the report that ends the input
// read before the last Pause. The program that gets it from its decoder has
// every key that this Reader took from the terminal.
func (r *Reader) Drained(mode int) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.paused && !r.closed && mode == drainMark+r.source%drainMarks
}

// Resume reads the terminal again after Pause.
func (r *Reader) Resume() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.paused || r.closed {
		return
	}
	r.paused = false
	if r.first != nil {
		close(r.first)
		r.first = nil
		return
	}
	prev := r.srcDone
	src, err := r.open()
	if err != nil {
		return
	}
	r.src = src
	r.source++
	r.srcDone = make(chan struct{})
	go func(done chan struct{}, source int) {
		<-prev
		select {
		case r.data <- chunk{}:
		case <-r.quit:
		}
		r.read(src, done, nil, nil, source)
	}(r.srcDone, r.source)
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

func (r *Reader) startSource(rest []byte) error {
	src, err := r.open()
	if err != nil {
		return err
	}
	r.src = src
	r.srcDone = make(chan struct{})
	go r.read(src, r.srcDone, r.first, rest, r.source)
	return nil
}

func (r *Reader) read(src io.Reader, done chan struct{}, first <-chan struct{}, rest []byte, source int) {
	defer close(done)
	if c, ok := src.(io.Closer); ok && r.file != nil {
		defer c.Close()
	}
	if first != nil {
		select {
		case <-first:
		case <-r.quit:
			return
		}
	}
	if len(rest) > 0 {
		select {
		case r.data <- chunk{b: rest}:
		case <-r.quit:
			return
		}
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
				select {
				case r.data <- chunk{paused: true, source: source}:
				case <-r.quit:
				}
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
	var pausedAt time.Time
	for {
		var tick <-chan time.Time
		at, held := r.scan.Deadline()
		r.pasting.Store(r.scan.Pasting())
		if held && pausedAt.IsZero() {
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
			if len(c.b) == 0 {
				timer.Stop()
				if c.paused {
					pausedAt = time.Now()
					if r.finishing.Load() {
						if tail := r.scan.Flush(out); len(tail) > 0 {
							_, _ = r.pw.Write(tail)
						}
					}
					rest := r.scan.Rest()
					r.rest.Store(&rest)
					_, _ = fmt.Fprintf(r.pw, "\x1b[?%d;0$y", drainMark+c.source%drainMarks)
				} else if !pausedAt.IsZero() {
					pause := time.Since(pausedAt)
					r.scan.stallAt = r.scan.stallAt.Add(pause)
					r.scan.heldTill = r.scan.heldTill.Add(pause)
					if !r.scan.lateTill.IsZero() {
						r.scan.lateTill = r.scan.lateTill.Add(pause)
					}
					pausedAt = time.Time{}
				}
				continue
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
