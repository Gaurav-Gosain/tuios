package federation

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

const (
	paneCallsMax   = 256
	paneCallsRetry = 30 * time.Second
)

func isPaneCall(verb string) bool {
	switch verb {
	case "resize-pane", "close-pane", "pane-agent", "pane-cwd", "pane-ports", "read-dir":
		return true
	}
	return false
}

type paneAnswer struct {
	raw json.RawMessage
	err error
}

type paneCall struct {
	id     int
	answer chan paneAnswer
}

type paneCalls struct {
	mu      sync.Mutex
	nextID  int
	waiting []paneCall
	lines   chan []byte
	done    chan struct{}
	rw      io.ReadWriteCloser
	failed  time.Time
}

func newPaneCalls(open func() (io.ReadWriteCloser, error)) *paneCalls {
	p := &paneCalls{lines: make(chan []byte, paneCallsMax), done: make(chan struct{})}
	go p.run(open)
	return p
}

func (p *paneCalls) run(open func() (io.ReadWriteCloser, error)) {
	rw, err := open()
	if err != nil {
		p.fail()
		return
	}
	p.mu.Lock()
	p.rw = rw
	gone := !p.failed.IsZero()
	p.mu.Unlock()
	if gone {
		_ = rw.Close()
		return
	}
	go p.read(bufio.NewReader(rw))
	for {
		select {
		case line := <-p.lines:
			if _, err := rw.Write(line); err != nil {
				p.fail()
				return
			}
		case <-p.done:
			return
		}
	}
}

func (p *paneCalls) read(br *bufio.Reader) {
	for {
		line, err := readBoundedLine(br, maxResponseLine)
		if err != nil {
			p.fail()
			return
		}
		p.mu.Lock()
		if len(p.waiting) == 0 {
			p.mu.Unlock()
			p.fail()
			return
		}
		c := p.waiting[0]
		p.mu.Unlock()
		raw, err := decodeResponse(line, c.id)
		remote, answered := errors.AsType[*RemoteError](err)
		if err != nil && !answered || answered && (remote.Code == "too_many_connections" || remote.Code == "upgrade_try_again") {
			p.fail()
			return
		}
		p.mu.Lock()
		if len(p.waiting) == 0 {
			p.mu.Unlock()
			return
		}
		p.waiting = p.waiting[1:]
		p.mu.Unlock()
		c.answer <- paneAnswer{raw, err}
	}
}

func (p *paneCalls) fail() {
	p.mu.Lock()
	if !p.failed.IsZero() {
		p.mu.Unlock()
		return
	}
	p.failed = time.Now()
	waiting, rw := p.waiting, p.rw
	p.waiting = nil
	close(p.done)
	p.mu.Unlock()
	for _, c := range waiting {
		select {
		case c.answer <- paneAnswer{err: errCallNotSent}:
		default:
		}
	}
	if rw != nil {
		go func() { _ = rw.Close() }()
	}
}

func (p *paneCalls) failedAt() time.Time {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.failed
}

func (p *paneCalls) call(ctx context.Context, verb string, params any) (json.RawMessage, error) {
	c := paneCall{answer: make(chan paneAnswer, 1)}
	p.mu.Lock()
	if !p.failed.IsZero() || len(p.waiting) >= paneCallsMax {
		p.mu.Unlock()
		return nil, errCallNotSent
	}
	p.nextID++
	c.id = p.nextID
	line, err := jsonx.Marshal(map[string]any{"id": c.id, "verb": verb, "params": params})
	if err != nil {
		p.mu.Unlock()
		return nil, errCallNotSent
	}
	if err := ctx.Err(); err != nil {
		p.mu.Unlock()
		return nil, err
	}
	select {
	case p.lines <- append(line, '\n'):
		p.waiting = append(p.waiting, c)
	default:
		p.mu.Unlock()
		return nil, errCallNotSent
	}
	p.mu.Unlock()
	select {
	case a := <-c.answer:
		return a.raw, a.err
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			p.fail()
		}
		return nil, ctx.Err()
	}
}

func (l *link) paneLine() *paneCalls {
	l.mu.Lock()
	defer l.mu.Unlock()
	m := l.mux
	if m == nil {
		return nil
	}
	if l.panes != nil && l.panesOver == m {
		if at := l.panes.failedAt(); at.IsZero() {
			return l.panes
		} else if time.Since(at) < paneCallsRetry {
			return nil
		}
	}
	l.panes, l.panesOver = newPaneCalls(func() (io.ReadWriteCloser, error) { return m.openStream(0, StreamOpen{}) }), m
	return l.panes
}
