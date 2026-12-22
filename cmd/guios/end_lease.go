package main

import (
	"sync"
	"time"
)

const leaseSettle = 100 * time.Millisecond

var leaseHold struct {
	sync.Mutex
	until time.Time
}

func holdLeases(d time.Duration) {
	leaseHold.Lock()
	defer leaseHold.Unlock()
	if until := time.Now().Add(d); until.After(leaseHold.until) {
		leaseHold.until = until
	}
}

func releaseLeases() {
	holdLeases(leaseSettle)
}

type paneResize struct {
	mu         sync.Mutex
	timer      *time.Timer
	due        time.Time
	next, sent [4]int
}

func (g *gated) ResizePixels(cols, rows, cellW, cellH int) error {
	g.resize.request([4]int{cols, rows, cellW, cellH}, g.Stream.ResizePixels)
	return nil
}

func (r *paneResize) request(size [4]int, send func(int, int, int, int) error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.next = size
	r.due = time.Now().Add(leaseSettle)
	if r.timer == nil {
		r.timer = time.AfterFunc(leaseSettle, func() { r.flush(send) })
	}
}

func (r *paneResize) flush(send func(int, int, int, int) error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	leaseHold.Lock()
	delay := max(time.Until(leaseHold.until), time.Until(r.due))
	leaseHold.Unlock()
	if delay > 0 {
		r.timer.Reset(delay)
		return
	}
	r.timer = nil
	s := r.next
	if s == r.sent || s[0] < shownPaneCols || s[1] <= 0 {
		return
	}
	if send(s[0], s[1], s[2], s[3]) == nil {
		r.sent = s
	}
}

func holdWindowResize() {
	holdLeases(motionLayout.Duration + leaseSettle)
}
