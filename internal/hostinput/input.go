package hostinput

import (
	"errors"
	"io"
	"os"
	"sync"
	"time"

	"github.com/muesli/cancelreader"
)

type pipeInput struct {
	pr *os.File

	mu      sync.Mutex
	left    *sync.Cond
	reading bool
	stopped bool
}

func newPipeInput(pr *os.File) *pipeInput {
	in := &pipeInput{pr: pr}
	in.left = sync.NewCond(&in.mu)
	return in
}

// Input is the pipe end Bubble Tea reads, as a plain reader. Bubble Tea waits
// for a File in a system call that holds one of the runtime's processors, and
// the runtime then wakes up to fifty times for each key to take it back. A
// read of Input parks its goroutine instead.
//
// Bubble Tea cannot end a read of a plain reader. Call EndRead before it
// gives the terminal away. A Reader has either a user of Input or a user of
// File, never both.
func (r *Reader) Input() io.Reader { return r.input }

// EndRead ends the read of Input that waits now, if there is one. The bytes
// that wait in the pipe stay there for the next read.
func (r *Reader) EndRead() {
	r.input.mu.Lock()
	defer r.input.mu.Unlock()
	r.input.stop()
}

func (in *pipeInput) stop() bool {
	in.stopped = in.pr.SetReadDeadline(time.Unix(1, 0)) == nil
	return in.stopped
}

func (in *pipeInput) Read(b []byte) (int, error) {
	in.mu.Lock()
	for in.reading && in.stop() {
		in.left.Wait()
	}
	in.reading = true
	if in.stopped {
		in.stopped = false
		_ = in.pr.SetReadDeadline(time.Time{})
	}
	in.mu.Unlock()
	n, err := in.pr.Read(b)
	in.mu.Lock()
	in.reading = false
	in.left.Signal()
	in.mu.Unlock()
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return n, cancelreader.ErrCanceled
	}
	return n, err
}
