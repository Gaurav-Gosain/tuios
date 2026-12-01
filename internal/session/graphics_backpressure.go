package session

import (
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

// A terminal that cannot keep up with a program stops reading from it, and the
// program waits in write() until the terminal catches up. The daemon reads a
// pane for several clients at once, so it cannot simply stop: the slowest
// client would then set the pace for all of them, and a client that stopped
// reading would freeze the program for everyone.
//
// A pane that streams kitty graphics is paced to its fastest client instead.
// Each client that is behind skips frames (kitty_frames.go), so no client's
// queue grows. Before each read of such a pane, the daemon waits while every
// client that paces the pane is behind. The pane's buffer fills and the
// program waits in write() until one client catches up. The fastest client
// then gets every frame, and the program runs at that client's rate.
//
// A client that lists FeatureGraphicsHold also says when its own terminal is
// behind. Each frame the daemon sends it is followed by a mark
// (MsgPTYGraphicsMark), and the client reports the mark (MsgPTYGraphicsTaken)
// once the frame was written to its terminal. Until then the client counts as
// behind, so one frame is in flight at a time. The client reads its socket at
// once whatever its terminal does, so without the marks the pane was read as
// fast as the program wrote, and a terminal slower than the program was
// handed several frames in each write and showed only the last.
//
// A wait ends after maxGraphicsHold. The pane is then read freely until some
// client catches up or a client's terminal takes a frame, so a client that
// takes nothing at all costs the program one maxGraphicsHold, not one per
// read. A read sees a client that keeps up with a pane read freely as behind
// nearly every time, because the next frame is already waiting for it, so the
// taken frame is what ends the free reads for a client that reports marks. Read-only viewers and clients on other
// machines never hold the pane. Every pane that does not stream graphics is
// read as before.
//
// A pane counts as streaming graphics for graphicsStreamWindow after it last
// wrote a kitty graphics command other than a query. Many programs send one
// query when they start, to learn whether the terminal draws images, and a
// text flood after it is read like any text.

var (
	// graphicsStreamWindow is how long a pane counts as streaming graphics
	// after its last kitty graphics command.
	graphicsStreamWindow = 5 * time.Second
	// maxGraphicsHold bounds one wait for a client to catch up.
	maxGraphicsHold = 250 * time.Millisecond
	// graphicsHoldPoll is how often a held pane checks its clients again
	// when no stream goroutine has woken it.
	graphicsHoldPoll = 5 * time.Millisecond
)

// streamsGraphics reports whether the pane wrote a kitty graphics command
// within graphicsStreamWindow.
func (p *PTY) streamsGraphics() bool {
	at := p.graphicsAt.Load()
	return at != 0 && time.Since(time.Unix(0, at)) < graphicsStreamWindow
}

// behind reports whether a client has not taken what the pane already gave
// it: a whole frame, half its byte bound or half its slots, or a frame its
// terminal has not taken.
func (sub *ptySubscriber) behind() bool {
	return sub.gfxSent.Load() > sub.gfxTaken.Load() ||
		sub.gapped.Load() ||
		sub.framesWaiting.Load() > 0 ||
		sub.queued.Load() > maxSubscriberQueue/2 ||
		sub.out.len() > subscriberSlots/2
}

// everyClientBehind reports whether at least one client paces the pane and
// every such client is behind.
func (p *PTY) everyClientBehind() bool {
	p.subscribersMu.RLock()
	defer p.subscribersMu.RUnlock()
	pacers := 0
	for _, sub := range p.subscribers {
		if sub.noPace.Load() {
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

// graphicsMarks numbers the graphics marks of every stream. One counter for
// all of them keeps a mark of a rebuilt stream above every mark the client
// reported for the stream before it.
var graphicsMarks atomic.Uint64

// PTYGraphicsMarkPayload is a graphics mark of a pane: the body of
// MsgPTYGraphicsMark and of MsgPTYGraphicsTaken.
type PTYGraphicsMarkPayload struct {
	PTYID string `json:"pty_id"`
	Mark  uint64 `json:"mark"`
}

// markFrameSent numbers a graphics frame the stream is about to send to a
// client that reports marks, and returns the mark, or 0 for a client that
// does not. From here until the client reports the mark, the client counts
// as behind.
func (sub *ptySubscriber) markFrameSent() uint64 {
	if !sub.gfxHold.Load() {
		return 0
	}
	mark := graphicsMarks.Add(1)
	sub.gfxSent.Store(mark)
	return mark
}

// maxFrameInFlight bounds how long a stream waits for the client to report the
// frame it has in flight before it sends the next one anyway.
var maxFrameInFlight = 250 * time.Millisecond

// waitFrameTaken waits, before a stream sends a frame, while the client has the
// last frame in flight: sent and not yet reported taken by its terminal. The
// frame stays on the queue meanwhile, so a newer frame of the same image drops
// it there (kitty_frames.go). A client slower than the program then skips
// frames on the daemon instead of taking every one into its own queue, where
// a slow one stopped reading its socket and was dropped by the write deadline:
// a client attaching to a pane that streams frames was. It reports false when
// the connection or the daemon ends.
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

// handlePTYGraphicsTaken records that the client's terminal took a pane's
// frames up to a mark, and wakes the pane if it is held.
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

// handlePTYGraphicsMark hands a graphics mark to its pane's handler.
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

// noteTerminalTook counts a frame that a pacing client's terminal took. A
// hold that ran out is armed again by it.
func (p *PTY) noteTerminalTook() {
	p.terminalTook.Add(1)
}

// wakePacer tells a held pane to check its clients again.
func (p *PTY) wakePacer() {
	if !p.holding.Load() {
		return
	}
	select {
	case p.paceWake <- struct{}{}:
	default:
	}
}

// holdForSlowSubscribers waits, before the pane is read again, while a pane
// that streams graphics has every client behind. It returns at once for any
// other pane. It takes no lock across the wait, so subscribing, unsubscribing
// and resizing go on while a pane is held. Only readOutput calls it.
func (p *PTY) holdForSlowSubscribers() {
	if !p.streamsGraphics() || !p.everyClientBehind() {
		p.holdSpent = false
		return
	}
	if p.holdSpent {
		// This wait already ran out. Read on until a client catches up or
		// a client's terminal takes a frame.
		if p.terminalTook.Load() == p.spentAt {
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
			p.holdSpent, p.spentAt = true, p.terminalTook.Load()
			p.holdsRanOut.Add(1)
			debugLog("[DEBUG] PTY %s: no client caught up in %s, reading on", p.ID[:8], maxGraphicsHold)
			return
		case <-p.paceWake:
		case <-tick.C:
		}
	}
}

// pacingReportEvery is how often a pane that held its program, skipped frames
// or cut a client's stream says so in the daemon log.
const pacingReportEvery = 2 * time.Second

// reportPacing writes one log line for what pacing did since the last line, at
// most once every pacingReportEvery. Only readOutput calls it.
func (p *PTY) reportPacing() {
	if time.Since(p.pacingReportAt) < pacingReportEvery {
		return
	}
	holds, held := p.holds.Load(), time.Duration(p.heldNanos.Load())
	ranOut, skipped, cut := p.holdsRanOut.Load(), p.framesSkipped.Load(), p.streamsCut.Load()
	last := p.pacingReported
	if holds == last.holds && skipped == last.skipped && cut == last.cut {
		return
	}
	p.pacingReportAt = time.Now()
	p.pacingReported = pacingCounts{holds: holds, held: held, ranOut: ranOut, skipped: skipped, cut: cut}
	LogBasic("PTY %s output pacing: held %d times for %s, %d ran out, %d frames skipped, %d streams cut",
		shortID(p.ID), holds-last.holds, (held - last.held).Round(time.Millisecond),
		ranOut-last.ranOut, skipped-last.skipped, cut-last.cut)
}

// pacingCounts is what reportPacing last reported.
type pacingCounts struct {
	holds, ranOut, skipped, cut int64
	held                        time.Duration
}
