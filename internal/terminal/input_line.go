package terminal

import (
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/charmbracelet/x/xpty"
)

const (
	inputStepAside = 25 * time.Millisecond
	inputWaitMax   = 1 << 20
	inputBufferMax = 4 << 10
)

type inputLine struct {
	sending sync.Mutex
	mu      sync.Mutex
	writing bool
	pty     xpty.Pty
	now     []byte
	waiting []byte
	first   chan error
	aside   *time.Timer
	run     func()
}

func (l *inputLine) send(pty xpty.Pty, input []byte) error {
	l.sending.Lock()
	defer l.sending.Unlock()
	l.mu.Lock()
	if l.writing {
		defer l.mu.Unlock()
		if len(l.waiting) > 0 && len(l.waiting)+len(input) > inputWaitMax {
			return errfmt.Errorf("the program in this pane does not read its input")
		}
		l.waiting = append(l.waiting, input...)
		return nil
	}
	if l.run == nil {
		l.run, l.first, l.aside = l.write, make(chan error, 1), time.NewTimer(inputStepAside)
	}
	select {
	case <-l.first:
	default:
	}
	l.writing, l.pty, l.now = true, pty, append(l.now[:0], input...)
	l.mu.Unlock()

	go l.run()
	l.aside.Reset(inputStepAside)
	defer l.aside.Stop()
	select {
	case err := <-l.first:
		return err
	case <-l.aside.C:
		return nil
	}
}

func (l *inputLine) write() {
	for {
		n, err := l.pty.Write(l.now)
		if err != nil {
			err = errfmt.Errorf("failed to write to PTY: %w", err)
		} else if n != len(l.now) {
			err = errfmt.Errorf("partial write to PTY: wrote %d of %d bytes", n, len(l.now))
		}
		l.mu.Lock()
		if cap(l.now) > inputBufferMax {
			l.now = nil
		}
		if err == nil && len(l.waiting) > 0 {
			l.now, l.waiting = l.waiting, nil
			l.mu.Unlock()
			continue
		}
		l.pty, l.waiting, l.writing = nil, nil, false
		l.first <- err
		l.mu.Unlock()
		return
	}
}
