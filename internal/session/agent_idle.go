package session

import (
	"sync"
	"time"
)

const (
	idleConfirmInterval = 100 * time.Millisecond
	idleConfirmCount    = 3
	idleConfirmCap      = 700 * time.Millisecond
	agentStartupGrace   = 3 * time.Second
	signInSettle        = 5 * time.Second
)

type idlePending struct {
	started       time.Time
	last          time.Time
	confirmations int
}

type harnessSeen struct {
	harness string
	at      time.Time
	typed   uint64
	worked  bool
}

type idleGate struct {
	mu      sync.Mutex
	pending map[string]*idlePending
	seen    map[string]harnessSeen
	timers  map[string]*time.Timer
	signIns map[string]time.Time
	clock   *waitClock
}

func (g *idleGate) signInWait(windowID string, asks bool, now time.Time) time.Duration {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !asks {
		delete(g.signIns, windowID)
		return 0
	}
	since, ok := g.signIns[windowID]
	if !ok {
		if g.signIns == nil {
			g.signIns = make(map[string]time.Time)
		}
		since = now
		g.signIns[windowID] = now
	}
	return max(signInSettle-g.clock.Since(since), 0)
}

func (g *idleGate) noteWorked(windowID string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if h, ok := g.seen[windowID]; ok && !h.worked {
		h.worked = true
		g.seen[windowID] = h
	}
}

func (g *idleGate) boxIsRest(windowID string, typed uint64) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	h, ok := g.seen[windowID]
	return ok && (h.worked || h.typed == typed)
}

func (g *idleGate) endGrace(windowID string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if h, ok := g.seen[windowID]; ok {
		h.at = h.at.Add(-agentStartupGrace)
		g.seen[windowID] = h
	}
}

func (g *idleGate) noteHarnessSeen(windowID, harness string, typed uint64, now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.seen == nil {
		g.seen = make(map[string]harnessSeen)
	}
	if h, ok := g.seen[windowID]; ok && h.harness == harness {
		return
	}
	g.seen[windowID] = harnessSeen{harness: harness, at: now, typed: typed}
	delete(g.pending, windowID)
}

func (g *idleGate) admit(windowID string, current AgentState, now time.Time) (publish bool, recheck time.Duration) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if h, ok := g.seen[windowID]; ok {
		if end := h.at.Add(agentStartupGrace); now.Before(end) {
			delete(g.pending, windowID)
			return false, end.Sub(now)
		}
	}
	if current != AgentStateWorking {
		delete(g.pending, windowID)
		return true, 0
	}
	p, ok := g.pending[windowID]
	if !ok {
		if g.pending == nil {
			g.pending = make(map[string]*idlePending)
		}
		g.pending[windowID] = &idlePending{started: now, last: now}
		return false, idleConfirmInterval
	}
	if now.Sub(p.started) >= idleConfirmCap {
		delete(g.pending, windowID)
		return true, 0
	}
	if since := now.Sub(p.last); since >= idleConfirmInterval {
		p.confirmations++
		p.last = now
	}
	if p.confirmations >= idleConfirmCount {
		delete(g.pending, windowID)
		return true, 0
	}
	wait := idleConfirmInterval - now.Sub(p.last)
	if left := idleConfirmCap - now.Sub(p.started); left < wait {
		wait = left
	}
	return false, max(wait, time.Millisecond)
}

func (g *idleGate) cancel(windowID string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.pending, windowID)
	if t := g.timers[windowID]; t != nil {
		t.Stop()
		delete(g.timers, windowID)
	}
}

func (g *idleGate) schedule(windowID string, after time.Duration, look func()) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.timers == nil {
		g.timers = make(map[string]*time.Timer)
	}
	if t := g.timers[windowID]; t != nil {
		t.Stop()
	}
	g.timers[windowID] = g.clock.AfterFunc(after, look)
}

func (g *idleGate) forget(windowID string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.pending, windowID)
	delete(g.seen, windowID)
	delete(g.signIns, windowID)
	if t := g.timers[windowID]; t != nil {
		t.Stop()
		delete(g.timers, windowID)
	}
}

func (g *idleGate) stop() {
	g.mu.Lock()
	defer g.mu.Unlock()
	for id, t := range g.timers {
		t.Stop()
		delete(g.timers, id)
	}
	clear(g.pending)
}
