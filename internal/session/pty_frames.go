package session

import (
	"strconv"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/testknob"
	"tuios.dev/vt"
	"tuios.dev/vt/snapshot"
)

// PTYFramePayload is one frame of a pane: its state without history, and the
// stream position it ends at (State.Seq).
type PTYFramePayload struct {
	PTYID string         `json:"pty_id"`
	State *TerminalState `json:"state"`
}

// PTYLagPayload is a client's report that it is behind on a pane's output.
type PTYLagPayload struct {
	PTYID string `json:"pty_id"`
}

// PTYFrameDrawnPayload is a client's report that it drew the frame of a pane
// that ends at stream position Seq.
type PTYFrameDrawnPayload struct {
	PTYID string `json:"pty_id"`
	Seq   int64  `json:"seq"`
}

var (
	frameInterval      = time.Second / 120
	frameRateWindow    = 50 * time.Millisecond
	frameExitBytes     = int64(32 << 10)
	frameQuietTurns    = 3
	frameQueueBytes    = int64(1 << 20)
	frameGraphicsQuiet = 2 * time.Second
	frameDrawnWait     = 100 * time.Millisecond
)

func frameEnterBytes() int {
	if kb, err := strconv.Atoi(testknob.String("pty_frame_enter_kb")); err == nil && kb > 0 {
		return kb << 10
	}
	return 512 << 10
}

type floodMeter struct {
	start time.Time
	bytes int
}

func (f *floodMeter) add(n int, now time.Time) bool {
	if now.Sub(f.start) >= frameRateWindow {
		f.start, f.bytes = now, 0
	}
	f.bytes += n
	return f.bytes >= frameEnterBytes()
}

func (p *PTY) framesWanted(sub *ptySubscriber, flooding, resized bool) bool {
	lagged := !resized && sub.lagged.Swap(false)
	if !flooding && !lagged && sub.queued.Load() < frameQueueBytes {
		return false
	}
	return !p.drewPictureLately()
}

func (p *PTY) drewPictureLately() bool {
	at := p.graphicsAt.Load()
	return at != 0 && time.Since(time.Unix(0, at)) <= frameGraphicsQuiet
}

func (p *PTY) frameState() (state *TerminalState, open bool) {
	p.terminalMu.RLock()
	if p.terminal == nil {
		p.terminalMu.RUnlock()
		return nil, false
	}
	open = p.terminal.IsSyncActive()
	state, finish := snapshot.CapturePacked(p.terminal, p.terminal.Width(), p.terminal.Height(), -1, 0)
	state.Seq = p.vtSeq
	gfx := p.graphicsLocked(nil, false)
	p.terminalMu.RUnlock()
	finish()
	if gfx.remap {
		_ = RemapSixelMarkers(state, nil)
	}
	return state, open
}

func (p *PTY) frameSeq() (seq int64, ok, open bool) {
	p.terminalMu.RLock()
	if p.terminal == nil {
		p.terminalMu.RUnlock()
		return 0, false, false
	}
	seq = p.vtSeq
	open = p.terminal.IsSyncActive()
	p.terminalMu.RUnlock()
	return seq, true, open
}

func (p *PTY) syncDeferScrollbackCompress() {
	p.terminalMu.Lock()
	if d, ok := p.terminal.(interface{ SetScrollbackDeferCompress(bool) }); ok {
		d.SetScrollbackDeferCompress(p.deferCompressRefs.Load() > 0)
	}
	p.terminalMu.Unlock()
}

func (p *PTY) incDeferScrollbackCompress() {
	if p.deferCompressRefs.Add(1) == 1 {
		p.syncDeferScrollbackCompress()
	}
}

func (p *PTY) decDeferScrollbackCompress() {
	if p.deferCompressRefs.Add(-1) == 0 {
		p.syncDeferScrollbackCompress()
	}
}

func (d *Daemon) streamFrames(cs *connState, pty *PTY, sub *ptySubscriber) *ptySubscriber {
	sub.gapped.Store(true)
	if dropQueued(sub) {
		return nil
	}
	pty.wakePacer()
	pty.noteFramed()
	pty.incDeferScrollbackCompress()
	defer pty.decDeferScrollbackCompress()

	tick := time.NewTicker(frameInterval)
	defer tick.Stop()
	last, prev := int64(-1), int64(-1)
	var sent *TerminalState
	var sentAt time.Time
	quiet, held := 0, 0
	ending := false
	send := func(state *TerminalState) bool {
		now := time.Now()
		if err := d.sendFrame(cs, pty.ID, state); err != nil {
			return false
		}
		pty.countFrame(sub, last, sentAt, now)
		sub.sent.Store(state.Seq)
		last, sent, sentAt = state.Seq, state, now
		return true
	}
	for {
		if sub.isAwayPaused() {
			if paused, closed := pty.pauseAway(sub, true); closed {
				return nil
			} else if paused {
				return sub
			}
		}
		if sub.waitsForDrawn(last, sentAt) && pty.graphicsAt.Load() == 0 {
			seq, ok, open := pty.frameSeq()
			if !ok {
				return nil
			}
			if open && held < 2 {
				held++
			} else {
				held = 0
				moved := last < 0 || seq != last
				if !ending {
					if prev >= 0 && seq-prev < frameExitBytes {
						quiet++
					} else {
						quiet = 0
					}
					prev = seq
					ending = quiet >= frameQuietTurns || pty.drewPictureLately()
				}
				if ending && !moved && pty.ringHolds(last) {
					break
				}
			}
		} else {
			state, open := pty.frameState()
			if state == nil {
				return nil
			}
			if open && held < 2 {
				held++
			} else {
				held = 0
				if resume, done := d.framePassedGraphics(cs, pty, sub, state, sent, last); done {
					if resume < 0 {
						return nil
					}
					last = resume
					break
				}
				moved := last < 0 || state.Seq != last
				if moved && !sub.waitsForDrawn(last, sentAt) {
					if !send(state) {
						return nil
					}
					moved = false
				}
				if !ending {
					if prev >= 0 && state.Seq-prev < frameExitBytes {
						quiet++
					} else {
						quiet = 0
					}
					prev = state.Seq
					ending = quiet >= frameQuietTurns || pty.drewPictureLately()
				}
				if ending && !moved && pty.ringHolds(last) {
					break
				}
			}
		}
		select {
		case <-cs.done:
			return nil
		case <-d.ctx.Done():
			return nil
		case <-tick.C:
		}
		if dropQueued(sub) {
			return nil
		}
	}
	pty.noteFrames()
	debugLog("[DEBUG] PTY %s: client %s gets bytes from %d", pty.ID[:8], cs.clientID, last)
	return pty.resumeFromFrame(cs.clientID, sub, last)
}

func (d *Daemon) framePassedGraphics(cs *connState, pty *PTY, sub *ptySubscriber, state, sent *TerminalState, last int64) (int64, bool) {
	if pty.graphicsAt.Load() == 0 {
		return 0, false
	}
	lo := last
	if lo < 0 {
		lo = sub.sent.Load()
	}
	from, found, only := pty.graphicsSince(lo, state.Seq)
	if !found {
		return 0, false
	}
	frame, resume := (*TerminalState)(nil), lo
	switch {
	case pty.laysOutKitty():
		if sent == nil {
			frame, resume = state, state.Seq
		}
	case only:
		frame, resume = state, from
	case from < lo && sent != nil:
		frame, resume = sent, from
	}
	if frame != nil {
		frame.Seq = resume
		frame.PendingInput = nil
		if err := d.sendFrame(cs, pty.ID, frame); err != nil {
			return -1, true
		}
		sub.sent.Store(resume)
	}
	return resume, true
}

func (p *PTY) laysOutKitty() bool {
	p.terminalMu.RLock()
	defer p.terminalMu.RUnlock()
	_, ok := p.terminal.(interface{ ReserveKittyPlacement(*vt.KittyCommand) })
	return ok
}

func (p *PTY) graphicsSince(lo, hi int64) (from int64, found, only bool) {
	p.subscribersMu.Lock()
	defer p.subscribersMu.Unlock()
	return p.gfx.spanSince(lo, hi)
}

func (sub *ptySubscriber) waitsForDrawn(last int64, sentAt time.Time) bool {
	return last >= 0 && sub.acks.Load() && sub.drawn.Load() < last && time.Since(sentAt) < frameDrawnWait
}

func (p *PTY) countFrame(sub *ptySubscriber, last int64, sentAt, now time.Time) {
	p.framesSent.Add(1)
	if last < 0 || !sub.acks.Load() {
		return
	}
	if sub.drawn.Load() >= last {
		p.framesPaced.Add(1)
	} else if now.Sub(sentAt) >= frameDrawnWait {
		p.framesUnpaced.Add(1)
	}
}

func (p *PTY) noteFrames() {
	LogBasic("PTY %s frames: %d streams, %d sent, %d after the client drew the last, %d with no report", shortID(p.ID), p.framed.Load(), p.framesSent.Load(), p.framesPaced.Load(), p.framesUnpaced.Load())
}

func (p *PTY) noteFramed() {
	n := p.framed.Add(1)
	now := time.Now().UnixNano()
	last := p.framedLogAt.Load()
	if now-last < int64(pacingReportEvery) || !p.framedLogAt.CompareAndSwap(last, now) {
		return
	}
	LogBasic("PTY %s output: %d client streams sent as frames so far", shortID(p.ID), n)
}

func dropQueued(sub *ptySubscriber) bool {
	_, closed := dropQueuedCount(sub)
	return closed
}

func dropQueuedCount(sub *ptySubscriber) (dropped int, closed bool) {
	for {
		c, ok, isClosed := sub.out.Pop()
		if isClosed {
			return dropped, true
		}
		if !ok {
			return dropped, false
		}
		dropped++
		if c.frame != nil {
			c.frame.take()
		} else {
			sub.queued.Add(-int64(len(c.data)))
		}
	}
}

func (d *Daemon) sendFrame(cs *connState, ptyID string, state *TerminalState) error {
	msg, err := NewMessage(MsgPTYFrame, &PTYFramePayload{PTYID: ptyID, State: state})
	if err != nil {
		return err
	}
	cs.sendMu.Lock()
	_ = cs.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	err = WriteMessage(cs.conn, msg)
	cs.sendMu.Unlock()
	if err != nil {
		cs.drop()
	}
	return err
}

func (p *PTY) ringHolds(seq int64) bool {
	p.outputMu.RLock()
	defer p.outputMu.RUnlock()
	if p.output == nil {
		return true
	}
	return seq >= p.outputSeq-int64(p.output.Len())
}

func (p *PTY) resumeFromFrame(clientID string, cur *ptySubscriber, seq int64) *ptySubscriber {
	p.subscribersMu.Lock()
	defer p.subscribersMu.Unlock()
	return p.resumeFromFrameLocked(clientID, cur, seq)
}

func (p *PTY) resumeFromFrameLocked(clientID string, cur *ptySubscriber, seq int64) *ptySubscriber {
	if sub, ok := p.subscribers[clientID]; !ok || sub != cur {
		return nil
	}
	cur.out.Close()
	delete(p.subscribers, clientID)
	p.subscribeLocked(clientID, seq, true)
	next := p.subscribers[clientID]
	next.noPace.Store(cur.noPace.Load())
	next.frames.Store(cur.frames.Load())
	next.acks.Store(cur.acks.Load())
	next.gfxHold.Store(cur.gfxHold.Load())
	next.away.Store(cur.away.Load())
	next.pictures.Store(cur.pictures.Load())
	next.mediaReader.Store(cur.mediaReader.Load())
	next.pictureCheck.Store(cur.pictureCheck.Load())
	p.wakePacer()
	return next
}

func (d *Daemon) handlePTYLag(cs *connState, msg *Message) error {
	var payload PTYLagPayload
	if err := msg.ParsePayload(&payload); err != nil {
		return errfmt.Errorf("invalid pty lag payload: %w", err)
	}
	cs.mu.Lock()
	sub := cs.ptySubscriptions[payload.PTYID]
	cs.mu.Unlock()
	if sub != nil && sub.frames.Load() {
		sub.lagged.Store(true)
	}
	return nil
}

func (d *Daemon) handlePTYFrameDrawn(cs *connState, msg *Message) error {
	var payload PTYFrameDrawnPayload
	if err := msg.ParsePayload(&payload); err != nil {
		return errfmt.Errorf("invalid pty frame drawn payload: %w", err)
	}
	cs.mu.Lock()
	sub := cs.ptySubscriptions[payload.PTYID]
	cs.mu.Unlock()
	if sub == nil || !sub.acks.Load() {
		return nil
	}
	for {
		seen := sub.drawn.Load()
		if payload.Seq <= seen || sub.drawn.CompareAndSwap(seen, payload.Seq) {
			return nil
		}
	}
}

// OnPTYFrame registers a handler for the frames of a pane. It is called on
// the read loop, in order with the pane's output. A pane subscribed after it
// is registered is sent as frames when it floods, if the daemon can.
func (c *TUIClient) OnPTYFrame(ptyID string, handler func(*TerminalState)) {
	c.ptyFrameHandlersMu.Lock()
	if handler == nil {
		delete(c.ptyFrameHandlers, ptyID)
	} else {
		c.ptyFrameHandlers[ptyID] = handler
	}
	c.ptyFrameHandlersMu.Unlock()
}

func (c *TUIClient) framesFor(ptyID string) bool {
	if !c.features.Has(FeaturePTYFrames) || !c.features.Has(FeatureRemoteHistory) {
		return false
	}
	c.ptyFrameHandlersMu.RLock()
	defer c.ptyFrameHandlersMu.RUnlock()
	return c.ptyFrameHandlers[ptyID] != nil
}

// ReportPTYLag tells the daemon that the client is behind on a pane, off the
// caller's goroutine.
func (c *TUIClient) ReportPTYLag(ptyID string) {
	msg, err := NewMessage(MsgPTYLag, &PTYLagPayload{PTYID: ptyID})
	if err != nil {
		return
	}
	go func() { _ = c.send(msg) }()
}

// ReportPTYFrameDrawn tells the daemon the client drew the frame of the pane
// that ends at seq. It sends off the caller's goroutine.
func (c *TUIClient) ReportPTYFrameDrawn(ptyID string, seq int64) {
	msg, err := NewMessage(MsgPTYFrameDrawn, &PTYFrameDrawnPayload{PTYID: ptyID, Seq: seq})
	if err != nil {
		return
	}
	go func() { _ = c.send(msg) }()
}

func (c *TUIClient) handlePTYFrame(msg *Message) {
	var payload PTYFramePayload
	if err := msg.ParsePayload(&payload); err != nil || payload.State == nil {
		return
	}
	c.ptyFrameHandlersMu.RLock()
	handler := c.ptyFrameHandlers[payload.PTYID]
	c.ptyFrameHandlersMu.RUnlock()
	if handler != nil {
		handler(payload.State)
	}
}
