package trpserver

import (
	"sync"
	"time"

	"tuios.dev/trp/transport"
)

const ackHold = 50 * time.Millisecond

type heldAcks struct {
	transport.Stream

	mu    sync.Mutex
	buf   []byte
	timer *time.Timer
	err   error
}

func (h *heldAcks) Write(p []byte) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.err != nil {
		return 0, h.err
	}
	h.buf = append(h.buf, p...)
	if h.timer == nil {
		h.timer = time.AfterFunc(ackHold, h.flush)
	}
	return len(p), nil
}

func (h *heldAcks) flush() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.timer != nil {
		h.timer.Stop()
		h.timer = nil
	}
	if len(h.buf) == 0 || h.err != nil {
		return
	}
	_, h.err = h.Stream.Write(h.buf)
	h.buf = h.buf[:0]
}

func (h *heldAcks) Close() error {
	h.flush()
	return h.Stream.Close()
}

func (a *attachment) holdAcks(pane string, h *heldAcks) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.acks == nil {
		a.acks = map[string]*heldAcks{}
	}
	a.acks[pane] = h
}

func (a *attachment) dropAcks(pane string, h *heldAcks) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.acks[pane] == h {
		delete(a.acks, pane)
	}
}

func (a *attachment) flushAcks(pane string) {
	a.mu.Lock()
	h := a.acks[pane]
	a.mu.Unlock()
	if h != nil {
		h.flush()
	}
}
