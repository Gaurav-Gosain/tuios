package main

import (
	"maps"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"
)

type paneMatch struct{ id string }

func paneTransition(id string) ui.ElementTransition {
	return ui.ElementTransition{Animation: &motionLayout, Colors: true, Match: paneMatch{id}}
}

var paneLeave = ui.ElementTransition{Animation: &motionQuick, Exit: &ui.Motion{Opacity: 0}}

var leaseHold struct {
	mu       sync.Mutex
	until    time.Time
	pending  map[*gated]heldAsk
	timer    *time.Timer
	deferred map[*gated][4]int
	released bool
}

type heldAsk struct {
	l    [4]int
	rest bool
}

func holdLeases(d time.Duration) {
	leaseHold.mu.Lock()
	defer leaseHold.mu.Unlock()
	until := time.Now().Add(d)
	if until.Before(leaseHold.until) {
		return
	}
	leaseHold.until = until
	if leaseHold.timer == nil {
		leaseHold.timer = time.AfterFunc(d, flushLeases)
	} else {
		leaseHold.timer.Reset(d)
	}
}

func releaseLeases() {
	leaseHold.mu.Lock()
	defer leaseHold.mu.Unlock()
	leaseHold.released = true
	leaseHold.until = time.Now().Add(leaseSettle)
	if leaseHold.timer == nil {
		leaseHold.timer = time.AfterFunc(leaseSettle, flushLeases)
	} else {
		leaseHold.timer.Reset(leaseSettle)
	}
}

const leaseSettle = 40 * time.Millisecond

func heldLease(g *gated, l [4]int, rest bool) bool {
	leaseHold.mu.Lock()
	defer leaseHold.mu.Unlock()
	if !time.Now().Before(leaseHold.until) {
		return false
	}
	if leaseHold.pending == nil {
		leaseHold.pending = map[*gated]heldAsk{}
	}
	leaseHold.pending[g] = heldAsk{l, rest}
	return true
}

func flushLeases() {
	leaseHold.mu.Lock()
	if d := time.Until(leaseHold.until); d > 0 {
		leaseHold.timer.Reset(d)
		leaseHold.mu.Unlock()
		return
	}
	held := leaseHold.pending
	leaseHold.pending = nil
	if leaseHold.deferred == nil {
		leaseHold.deferred = map[*gated][4]int{}
	}
	deferred := leaseHold.deferred
	send := map[*gated][4]int{}
	for g, h := range held {
		delete(deferred, g)
		if h.rest {
			send[g] = h.l
			continue
		}
		if end, ok := g.endFor(); ok {
			send[g] = end
		} else {
			deferred[g] = h.l
		}
	}
	if leaseHold.released {
		maps.Copy(send, deferred)
		clear(deferred)
		leaseHold.released = false
	}
	leaseHold.mu.Unlock()
	for g, l := range send {
		_ = g.send(l)
	}
}

func (g *gated) ResizePixels(cols, rows, cellW, cellH int) error {
	noteCell(cellW, cellH)
	l := [4]int{cols, rows, cellW, cellH}
	if winResizing.Load() {
		holdLeases(time.Duration(winHold.Load()))
	}
	if heldLease(g, l, !tilesMoving.Load() || winResizing.Load()) {
		return nil
	}
	leaseHold.mu.Lock()
	delete(leaseHold.deferred, g)
	leaseHold.mu.Unlock()
	return g.send(l)
}

type motionWatch struct {
	view, layout string
	last, now    map[string]bool
	placed       map[string]bool
	width        map[string]float32
	tiles        map[string]*tileAnim
	moved        bool
	dragging     string
	ghost        paneGhost
	landing      paneGhost
	guess        guessShown
	top          string
}

func (m *motionWatch) isNew(id string) bool { return m.last != nil && !m.last[id] }

func (a *App) watchPanes(view, layout string) {
	m := &a.motion
	if view != m.view {
		m.last, m.top, m.tiles, m.moved = nil, "", nil, false
	} else {
		m.last = m.now
		if layout != m.layout {
			holdLeases(motionLayout.Duration + 40*time.Millisecond)
		}
	}
	m.view, m.layout, m.now, m.placed, m.width = view, layout, map[string]bool{}, map[string]bool{}, map[string]float32{}
	m.dragging = ""
}

func (m *motionWatch) notePane(id string) {
	if m.now != nil {
		m.now[id] = true
	}
}

type guessShown struct {
	id string
	at frac
}

type paneGhost struct {
	pane string
	at   frac
	when time.Time
}
