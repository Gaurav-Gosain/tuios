package session

import (
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/ring"
)

var (
	graphicsStreamWindow = 5 * time.Second
	maxGraphicsHold      = 250 * time.Millisecond
	graphicsHoldPoll     = 5 * time.Millisecond
)

func (p *PTY) streamsGraphics() bool {
	at := p.graphicsAt.Load()
	return at != 0 && time.Since(time.Unix(0, at)) < graphicsStreamWindow
}

func (sub *ptySubscriber) behind() bool {
	return sub.gfxSent.Load() > sub.gfxTaken.Load() ||
		sub.gapped.Load() ||
		sub.framesWaiting.Load() > 0 ||
		sub.queued.Load() > maxSubscriberQueue/2 ||
		sub.out.Len() > ring.QueueSlots/2
}

func (p *PTY) everyClientBehind() bool {
	p.subscribersMu.RLock()
	defer p.subscribersMu.RUnlock()
	pacers := 0
	for _, sub := range p.subscribers {
		if sub.noPace.Load() || sub.isAwayPaused() {
			continue
		}
		if !sub.behind() {
			return false
		}
		pacers++
	}
	return pacers > 0
}

// SetPacing says whether a client may hold this pane while it is behind. A
// read-only viewer and a client on another machine may not.
func (p *PTY) SetPacing(clientID string, paces bool) {
	p.subscribersMu.RLock()
	defer p.subscribersMu.RUnlock()
	if sub := p.subscribers[clientID]; sub != nil {
		sub.noPace.Store(!paces)
	}
	p.wakePacer()
}

var graphicsMarks atomic.Uint64

// PTYGraphicsMarkPayload is a graphics mark of a pane: the body of
// MsgPTYGraphicsMark and of MsgPTYGraphicsTaken.
type PTYGraphicsMarkPayload struct {
	PTYID string `json:"pty_id"`
	Mark  uint64 `json:"mark"`
}

func (sub *ptySubscriber) markFrameSent() uint64 {
	if !sub.gfxHold.Load() {
		return 0
	}
	mark := graphicsMarks.Add(1)
	sub.gfxSent.Store(mark)
	return mark
}

var maxFrameInFlight = 250 * time.Millisecond

func (sub *ptySubscriber) waitFrameTaken(done, stop <-chan struct{}) bool {
	if !sub.gfxHold.Load() || sub.gfxSent.Load() <= sub.gfxTaken.Load() {
		return true
	}
	limit := time.NewTimer(maxFrameInFlight)
	defer limit.Stop()
	for sub.gfxSent.Load() > sub.gfxTaken.Load() {
		select {
		case <-sub.gfxWake:
		case <-limit.C:
			return true
		case <-done:
			return false
		case <-stop:
			return false
		}
	}
	return true
}

func (d *Daemon) handlePTYGraphicsTaken(cs *connState, msg *Message) error {
	var payload PTYGraphicsMarkPayload
	if err := msg.ParsePayload(&payload); err != nil {
		return errfmt.Errorf("invalid pty graphics taken payload: %w", err)
	}
	cs.mu.Lock()
	sub := cs.ptySubscriptions[payload.PTYID]
	sessionID := cs.sessionID
	cs.mu.Unlock()
	if sub == nil {
		return nil
	}
	advanced := false
	for {
		seen := sub.gfxTaken.Load()
		if payload.Mark <= seen {
			break
		}
		if sub.gfxTaken.CompareAndSwap(seen, payload.Mark) {
			advanced = true
			break
		}
	}
	select {
	case sub.gfxWake <- struct{}{}:
	default:
	}
	if session := d.manager.GetSessionByID(sessionID); session != nil {
		if pty := session.GetPTY(payload.PTYID); pty != nil {
			if advanced && !sub.noPace.Load() {
				pty.noteTerminalTook()
			}
			pty.wakePacer()
		}
	}
	return nil
}

// OnPTYGraphicsMark registers a handler for the graphics marks of a pane, or
// with nil removes it. It is called on the read loop, in order with the pane's
// output.
func (c *TUIClient) OnPTYGraphicsMark(ptyID string, handler func(mark uint64)) {
	c.ptyFrameHandlersMu.Lock()
	defer c.ptyFrameHandlersMu.Unlock()
	if handler == nil {
		delete(c.ptyMarkHandlers, ptyID)
		return
	}
	if c.ptyMarkHandlers == nil {
		c.ptyMarkHandlers = make(map[string]func(uint64))
	}
	c.ptyMarkHandlers[ptyID] = handler
}

func (c *TUIClient) handlePTYGraphicsMark(msg *Message) {
	var payload PTYGraphicsMarkPayload
	if err := msg.ParsePayload(&payload); err != nil {
		return
	}
	c.ptyFrameHandlersMu.RLock()
	handler := c.ptyMarkHandlers[payload.PTYID]
	c.ptyFrameHandlersMu.RUnlock()
	if handler != nil {
		handler(payload.Mark)
	}
}

// ReportPTYGraphicsTaken tells the daemon the client's terminal took a pane's
// frames up to mark. It sends on the caller's goroutine.
func (c *TUIClient) ReportPTYGraphicsTaken(ptyID string, mark uint64) error {
	msg, err := NewMessage(MsgPTYGraphicsTaken, &PTYGraphicsMarkPayload{PTYID: ptyID, Mark: mark})
	if err != nil {
		return err
	}
	return c.send(msg)
}

func (p *PTY) noteTerminalTook() {
	p.terminalTook.Add(1)
}

func (p *PTY) wakePacer() {
	if !p.holding.Load() {
		return
	}
	select {
	case p.paceWake <- struct{}{}:
	default:
	}
}

func (p *PTY) holdForSlowSubscribers() {
	if !p.streamsGraphics() || !p.everyClientBehind() {
		p.holdSpent = false
		return
	}
	if p.holdSpent {
		if p.terminalTook.Load() == p.spentAt && p.framesRead.Load() == p.spentFrames {
			return
		}
		p.holdSpent = false
	}
	p.holding.Store(true)
	defer p.holding.Store(false)
	select {
	case <-p.paceWake:
	default:
	}
	start := time.Now()
	defer func() {
		p.holds.Add(1)
		p.heldNanos.Add(int64(time.Since(start)))
	}()
	limit := time.NewTimer(maxGraphicsHold)
	defer limit.Stop()
	tick := time.NewTicker(graphicsHoldPoll)
	defer tick.Stop()
	for p.everyClientBehind() {
		select {
		case <-p.ctx.Done():
			return
		case <-limit.C:
			p.holdSpent, p.spentAt, p.spentFrames = true, p.terminalTook.Load(), p.framesRead.Load()
			p.holdsRanOut.Add(1)
			debugLog("[DEBUG] PTY %s: no client caught up in %s, reading on", p.ID[:8], maxGraphicsHold)
			return
		case <-p.paceWake:
		case <-tick.C:
		}
	}
}

const pacingReportEvery = 2 * time.Second

func (p *PTY) reportPacing() {
	holds := p.holds.Load()
	skipped := p.framesSkipped.Load()
	cut := p.streamsCut.Load()
	last := p.pacingReported
	if holds == last.holds && skipped == last.skipped && cut == last.cut {
		return
	}
	if time.Since(p.pacingReportAt) < pacingReportEvery {
		return
	}
	held := time.Duration(p.heldNanos.Load())
	ranOut := p.holdsRanOut.Load()
	p.pacingReportAt = time.Now()
	p.pacingReported = pacingCounts{holds: holds, held: held, ranOut: ranOut, skipped: skipped, cut: cut}
	LogBasic("PTY %s output pacing: held %d times for %s, %d ran out, %d frames skipped, %d streams cut",
		shortID(p.ID), holds-last.holds, (held - last.held).Round(time.Millisecond),
		ranOut-last.ranOut, skipped-last.skipped, cut-last.cut)
}

type pacingCounts struct {
	holds, ranOut, skipped, cut int64
	held                        time.Duration
}
