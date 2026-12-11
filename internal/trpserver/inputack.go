package trpserver

import (
	"sync"
	"time"

	"tuios.dev/trp/session"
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
	carried := a.lc != nil && a.lc.outputAcks
	a.mu.Unlock()
	if h != nil && !carried {
		h.flush()
	}
}

func (a *attachment) outputAcks(lc *linkConn, pane string) func() (uint64, bool) {
	if !lc.outputAcks {
		return nil
	}
	in := a.cs.inputState(a.id, pane)
	var carried uint64
	return func() (uint64, bool) {
		seq := a.carryAck(pane, in)
		if seq <= carried {
			return 0, false
		}
		carried = seq
		return seq, true
	}
}

func (a *attachment) carryAck(pane string, in *session.InputState) uint64 {
	a.mu.Lock()
	h := a.acks[pane]
	a.mu.Unlock()
	if h == nil {
		return in.Applied()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	seq := in.Applied()
	h.buf = h.buf[:0]
	if h.timer != nil {
		h.timer.Stop()
		h.timer = nil
	}
	return seq
}
