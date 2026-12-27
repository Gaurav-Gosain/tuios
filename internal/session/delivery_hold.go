package session

import (
	"sync"
	"sync/atomic"
	"time"
)

const deliveryHoldMax = 2 * time.Second

type deliveryHold struct {
	on    atomic.Bool
	mu    sync.Mutex
	done  chan struct{}
	until time.Time
}

func (h *deliveryHold) current() (chan struct{}, time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.done == nil || !time.Now().Before(h.until) {
		return nil, time.Time{}
	}
	return h.done, h.until
}

func (h *deliveryHold) wait() {
	if !h.on.Load() {
		return
	}
	for {
		done, until := h.current()
		if done == nil {
			return
		}
		timer := time.NewTimer(time.Until(until))
		select {
		case <-done:
		case <-timer.C:
		}
		timer.Stop()
	}
}

func (h *deliveryHold) take() func() {
	for {
		h.wait()
		h.mu.Lock()
		if h.done != nil && time.Now().Before(h.until) {
			h.mu.Unlock()
			continue
		}
		done := make(chan struct{})
		h.done, h.until = done, time.Now().Add(deliveryHoldMax)
		h.on.Store(true)
		h.mu.Unlock()
		return func() {
			h.mu.Lock()
			if h.done == done {
				h.done = nil
				h.on.Store(false)
			}
			h.mu.Unlock()
			close(done)
		}
	}
}

type deliveryHolder interface {
	holdForDelivery() (promptPane, func())
}

type heldPTY struct{ p *PTY }

func (h heldPTY) BracketedPasteOn() bool { return h.p.BracketedPasteOn() }
func (h heldPTY) FocusReportingOn() bool { return h.p.FocusReportingOn() }
func (h heldPTY) LastOutput() int64      { return h.p.LastOutput() }

func (h heldPTY) Write(data []byte) (int, error) { return h.p.writeNow(data, nil, nil) }

func (p *PTY) holdForDelivery() (promptPane, func()) {
	return heldPTY{p}, p.deliveryHold.take()
}
