//go:build sim

// Package simworld runs the real daemon of tuios in one process with a virtual
// clock: its panes run Go programs, its clients connect over memory and its
// links to other machines are pipes. A test runs in a synctest bubble, so an
// hour of waiting costs nothing, and "nothing more happens" is a fact and no
// guess.
package simworld

import (
	"errors"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

// Program is what a pane runs in place of a process. It returns its exit code.
type Program func(p *Proc) int

// Proc is one running program and the terminal it has.
type Proc struct {
	Args []string
	env  []string
	exe  string

	in, out *stream
	mu      sync.Mutex
	size    [2]int
	started bool
	done    chan struct{}
	code    int
	lookup  func(name string) Program
}

func newProc(w, h int, lookup func(string) Program) *Proc {
	return &Proc{in: newStream(), out: newStream(), size: [2]int{w, h}, done: make(chan struct{}), lookup: lookup}
}

// Env is the value of a variable the pane was started with.
func (p *Proc) Env(key string) string {
	for _, kv := range p.env {
		if v, ok := strings.CutPrefix(kv, key+"="); ok {
			return v
		}
	}
	return ""
}

// Keys reads what was typed into the pane.
func (p *Proc) Keys(b []byte) (int, error) { return p.in.Read(b) }

// Print writes to the pane's screen.
func (p *Proc) Print(s string) { _, _ = p.out.Write([]byte(s)) }

// Read gives the daemon what the program printed.
func (p *Proc) Read(b []byte) (int, error) { return p.out.Read(b) }

// Write types into the program.
func (p *Proc) Write(b []byte) (int, error) { return p.in.Write(b) }

// Close hangs the program up.
func (p *Proc) Close() error {
	p.in.close()
	p.out.close()
	return nil
}

// Fd is no descriptor.
func (p *Proc) Fd() uintptr { return ^uintptr(0) }

// Name is the name of the terminal.
func (p *Proc) Name() string { return "" }

// Resize sets the size.
func (p *Proc) Resize(w, h int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.size = [2]int{w, h}
	return nil
}

// Size is the size in cells.
func (p *Proc) Size() (int, int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.size[0], p.size[1], nil
}

// Start runs the program that cmd names.
func (p *Proc) Start(cmd *exec.Cmd) error {
	if p.started {
		return errors.New("simworld: already started")
	}
	p.started = true
	p.Args, p.env, p.exe = cmd.Args, cmd.Env, cmd.Path
	run := p.lookup(filepath.Base(cmd.Path))
	go func() {
		defer close(p.done)
		p.code = run(p)
		p.out.close()
	}()
	return nil
}

// GuestExit waits for the end of the program.
func (p *Proc) GuestExit() int {
	<-p.done
	return p.code
}

// GuestProgram is the path and argv of the program, and whether it still runs.
func (p *Proc) GuestProgram() (string, []string, bool) {
	select {
	case <-p.done:
		return p.exe, p.Args, false
	default:
		return p.exe, p.Args, p.started
	}
}

type stream struct {
	mu     sync.Mutex
	cond   *sync.Cond
	buf    []byte
	closed bool
	frozen bool
}

func newStream() *stream {
	s := &stream{}
	s.cond = sync.NewCond(&s.mu)
	return s
}

func (s *stream) Write(b []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return 0, io.ErrClosedPipe
	}
	s.buf = append(s.buf, b...)
	s.cond.Broadcast()
	return len(b), nil
}

func (s *stream) Read(b []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for (len(s.buf) == 0 || s.frozen) && !s.closed {
		s.cond.Wait()
	}
	if len(s.buf) == 0 || s.frozen {
		return 0, io.EOF
	}
	n := copy(b, s.buf)
	s.buf = s.buf[n:]
	return n, nil
}

func (s *stream) freeze() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.frozen = true
}

func (s *stream) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	s.cond.Broadcast()
}
