package session

import (
	"log"
	"runtime/debug"
	"sync"
	"time"
)

const requestDrainWait = 250 * time.Millisecond

const upgradeTryAgainText = "the daemon is being upgraded live. Nothing was done. Make the call again on a new connection"

type gateState int

const (
	gateOpen gateState = iota
	gateShut
	gateCut
	gateEnded
)

type requestGate struct {
	mu      sync.Mutex
	state   gateState
	active  int
	waiting int
	changed chan struct{}
}

func (g *requestGate) signalLocked() {
	if g.changed != nil {
		close(g.changed)
		g.changed = nil
	}
}

func (g *requestGate) awaitLocked(stop <-chan struct{}, timeout <-chan time.Time) bool {
	if g.changed == nil {
		g.changed = make(chan struct{})
	}
	changed := g.changed
	g.mu.Unlock()
	defer g.mu.Lock()
	select {
	case <-changed:
		return true
	case <-stop:
		return false
	case <-timeout:
		return false
	}
}

func (g *requestGate) enter(stop <-chan struct{}) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.waiting++
	for g.state != gateOpen {
		if g.state == gateEnded || !g.awaitLocked(stop, nil) {
			return false
		}
	}
	g.waiting--
	g.active++
	return true
}

func (g *requestGate) tryEnter() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.state != gateOpen {
		return false
	}
	g.active++
	return true
}

func (g *requestGate) leave() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.active--; g.active == 0 {
		g.signalLocked()
	}
}

func (g *requestGate) turnedAway() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.waiting--; g.waiting == 0 {
		g.signalLocked()
	}
}

func (g *requestGate) mayAnswer(stop <-chan struct{}) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	for g.state == gateCut || g.state == gateEnded {
		if !g.awaitLocked(stop, nil) {
			return false
		}
	}
	return true
}

func (g *requestGate) shut(wait time.Duration) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.state = gateShut
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for g.active > 0 && g.awaitLocked(nil, timer.C) {
	}
	g.state = gateCut
}

func (g *requestGate) end() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.state = gateEnded
	g.signalLocked()
}

func (g *requestGate) awaitTurnedAway(wait time.Duration) {
	g.mu.Lock()
	defer g.mu.Unlock()
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for g.waiting > 0 && g.awaitLocked(nil, timer.C) {
	}
}

func (g *requestGate) open() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.state = gateOpen
	g.signalLocked()
}

func (d *Daemon) gated(cs *connState, f func()) func() {
	return func() {
		if !d.requests.enter(cs.done) {
			d.requests.turnedAway()
			return
		}
		defer d.requests.leave()
		f()
	}
}

func outsideRequestGate(verb string) bool {
	return verb == "hello" || verb == "daemon-upgrade" || verb == "test-handoff"
}

func errUpgradeTryAgain() *verbError {
	return hintedVerbError(ErrVerbUpgradeTryAgain, upgradeTryAgainText, &VerbHint{
		Detail: "The upgraded daemon answers the call. The connection closes now.",
	})
}

type heldMessage struct {
	msg     *Message
	release func()
}

type heldMessages struct {
	mu      sync.Mutex
	queue   []heldMessage
	serving bool
}

func (d *Daemon) serveOrHold(cs *connState, msg *Message, release func()) {
	switch msg.Type {
	case MsgHello, MsgInput, MsgCommandResult:
		d.serveMessage(cs, msg, release)
		return
	}
	h := &cs.held
	h.mu.Lock()
	if !h.serving && d.requests.tryEnter() {
		h.mu.Unlock()
		defer d.requests.leave()
		d.serveMessage(cs, msg, release)
		return
	}
	h.queue = append(h.queue, heldMessage{msg, release})
	start := !h.serving
	h.serving = true
	h.mu.Unlock()
	if start {
		d.goTracked(func() { d.serveHeld(cs) })
	}
}

func (d *Daemon) serveHeld(cs *connState) {
	h := &cs.held
	for {
		h.mu.Lock()
		if len(h.queue) == 0 {
			h.queue, h.serving = nil, false
			h.mu.Unlock()
			return
		}
		next := h.queue[0]
		h.queue = h.queue[1:]
		h.mu.Unlock()
		if !d.requests.enter(cs.done) {
			d.requests.turnedAway()
			next.release()
			continue
		}
		d.serveHeldMessage(cs, next)
	}
}

func (d *Daemon) serveHeldMessage(cs *connState, m heldMessage) {
	defer d.requests.leave()
	defer func() {
		if r := recover(); r != nil {
			log.Printf("PANIC serving a message of %s: %v\n%s", cs.clientID, r, debug.Stack())
			_ = cs.conn.Close()
		}
	}()
	d.serveMessage(cs, m.msg, m.release)
}
