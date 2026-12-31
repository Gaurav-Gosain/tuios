package session

import (
	"net"
	"runtime"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/testknob"
)

var (
	streamFrameInterval = time.Millisecond
	streamFloodBytes    = 4096
)

const (
	contendedPiece = 64 * 1024
	smallWrite     = 4 * 1024
)

const streamBatchKeep = 32 * 1024

func (d *Daemon) streamPTYOutput(cs *connState, pty *PTY, sub *ptySubscriber) {
	installDirectSend(cs, sub)
	defer func() {
		detachDirectSend(sub)
		sub.directState.Store(0)
		pty.unsubscribeSub(cs.clientID, sub)
		cs.mu.Lock()
		if cs.ptySubscriptions[pty.ID] == sub {
			delete(cs.ptySubscriptions, pty.ID)
		}
		cs.mu.Unlock()
	}()

	const maxBatch = 256 * 1024
	var batch []byte
	queue := &sub.out
	var mark uint64
	take := func(c ptyChunk) {
		n := len(batch)
		batch = takeChunk(batch, c, sub)
		if c.frame != nil && len(batch) > n {
			if m := sub.markFrameSent(); m != 0 {
				mark = m
			}
		}
		pty.wakePacer()
	}

	var windowStart time.Time
	var deadlineSet time.Time
	windowBytes := 0
	var hold *time.Timer
	var trim *time.Timer
	var armed time.Time
	noted := 0
	var resize ptyChunk
	var screen *TerminalState
	var flood floodMeter

	for {
		select {
		case <-cs.done:
			return
		case <-d.ctx.Done():
			return
		default:
		}
		if sub.isAwayPaused() {
			detachDirectSend(sub)
			sub.directState.Store(0)
			paused, closed := pty.pauseAway(sub, false)
			if closed {
				return
			}
			if !paused {
				continue
			}
			pty.wakePacer()
			if wait := cs.awayWait(); wait != nil {
				select {
				case <-cs.done:
					return
				case <-d.ctx.Done():
					return
				case <-wait:
				case <-queue.Wake():
				}
			}
			continue
		}
		if sub.awaySkipped.Load() {
			detachDirectSend(sub)
			sub.directState.Store(0)
			next := d.resyncAfterAway(cs, pty, sub)
			if next == nil {
				return
			}
			if next == sub {
				sub.awaySkipped.Store(false)
				installDirectSend(cs, sub)
				continue
			}
			cs.mu.Lock()
			if cs.ptySubscriptions[pty.ID] == sub {
				cs.ptySubscriptions[pty.ID] = next
			}
			cs.mu.Unlock()
			queue, sub = &next.out, next
			installDirectSend(cs, sub)
			flood = floodMeter{}
			continue
		}
		if sub.directState.Load() != 2 {
			for !sub.directState.CompareAndSwap(0, 2) {
				runtime.Gosched()
			}
		}
		chunk, ok, closed := queue.Pop()
		if closed {
			return
		}
		if !ok {
			sub.directState.Store(0)
			if queue.Len() > 0 {
				continue
			}
			var trimC <-chan time.Time
			if queue.Oversized() || cap(batch) > streamBatchKeep {
				if trim == nil {
					trim = time.NewTimer(queueTrimAfter)
				} else {
					trim.Reset(queueTrimAfter)
				}
				armed = time.Now()
				trimC = trim.C
			}
			select {
			case <-cs.done:
				return
			case <-d.ctx.Done():
				return
			case <-queue.Wake():
			case <-trimC:
				queue.Trim()
				if cap(batch) > streamBatchKeep {
					batch = nil
					noted = 0
					queue.noteBatch(0, time.Since(armed))
				}
			}
			continue
		}
		if chunk.frame != nil && !sub.waitFrameTaken(cs.done, d.ctx.Done()) {
			return
		}
		batch = batch[:0]
		resize = ptyChunk{}
		screen = chunk.screen
		if screen != nil || chunk.frame != nil && chunk.frame.state.Load() == frameDropped {
			goto send
		}
		if !chunk.isResize() && windowBytes >= streamFloodBytes {
			if wait := streamFrameInterval - time.Since(windowStart); wait > 0 {
				if hold == nil {
					hold = time.NewTimer(wait)
				} else {
					hold.Reset(wait)
				}
				select {
				case <-hold.C:
				case <-cs.done:
					return
				case <-d.ctx.Done():
					return
				}
			}
		}
		if chunk.isResize() {
			resize = chunk
		} else {
			take(chunk)
			for len(batch) < maxBatch {
				more, ok, _ := queue.Pop()
				if !ok {
					goto send
				}
				if more.isResize() {
					resize = more
					goto send
				}
				if more.screen != nil {
					screen = more.screen
					goto send
				}
				take(more)
			}
		}
	send:
		if sub.isAwayPaused() {
			paused, closed := pty.pauseAway(sub, true)
			if closed {
				return
			}
			if paused {
				batch = batch[:0]
				resize = ptyChunk{}
				mark = 0
				continue
			}
		}
		if c := cap(batch); c != noted {
			noted = c
			queue.noteBatch(c, 0)
		}
		flooding := sub.frames.Load() && flood.add(len(batch), time.Now())
		for out := batch; len(out) > 0; {
			if len(out) <= smallWrite {
				cs.sendMu.LockSmall()
			} else {
				cs.sendMu.Lock()
			}
			n := min(len(out), maxBatch)
			if cs.sendMu.Waiting() > 0 {
				n = min(n, contendedPiece)
			}
			piece := out[:n]
			out = out[n:]
			now := time.Now()
			if now.Sub(deadlineSet) >= time.Second {
				_ = cs.conn.SetWriteDeadline(now.Add(5 * time.Second))
				deadlineSet = now
			}
			err := WritePTYOutput(cs.conn, pty.ID, piece)
			cs.sendMu.Unlock()
			if now.Sub(windowStart) >= streamFrameInterval {
				windowStart, windowBytes = now, len(piece)
			} else {
				windowBytes += len(piece)
			}
			if err != nil {
				cs.drop()
				return
			}
		}
		if mark != 0 {
			if err := d.sendMessage(cs, MsgPTYGraphicsMark, &PTYGraphicsMarkPayload{PTYID: pty.ID, Mark: mark}); err != nil {
				return
			}
			mark = 0
		}
		if screen != nil {
			if err := d.sendFrame(cs, pty.ID, screen); err != nil {
				return
			}
		}
		if resize.isResize() {
			if err := d.sendMessage(cs, MsgPTYResized, &PTYResizedPayload{
				PTYID:  pty.ID,
				Width:  resize.width,
				Height: resize.height,
			}); err != nil {
				return
			}
		}
		if sub.frames.Load() && pty.framesWanted(sub, flooding, resize.isResize()) {
			detachDirectSend(sub)
			sub.directState.Store(0)
			next := d.streamFrames(cs, pty, sub)
			if next == nil {
				return
			}
			if next != sub {
				cs.mu.Lock()
				if cs.ptySubscriptions[pty.ID] == sub {
					cs.ptySubscriptions[pty.ID] = next
				}
				cs.mu.Unlock()
				queue, sub = &next.out, next
			}
			installDirectSend(cs, sub)
			flood = floodMeter{}
			continue
		}
		if q, next := pty.resumeAfterGap(cs.clientID, sub); q != nil {
			detachDirectSend(sub)
			sub.directState.Store(0)
			cs.mu.Lock()
			if cs.ptySubscriptions[pty.ID] == sub {
				cs.ptySubscriptions[pty.ID] = next
			}
			cs.mu.Unlock()
			queue, sub = q, next
			installDirectSend(cs, sub)
		}
	}
}

func takeChunk(batch []byte, c ptyChunk, sub *ptySubscriber) []byte {
	if c.frame != nil {
		if c.frame.take() {
			if c.frame.pic != nil {
				if data, _ := c.frame.pic.answer(sub); data != nil {
					return append(batch, data...)
				}
			}
			for _, part := range c.frame.parts {
				batch = append(batch, part...)
			}
		}
		return batch
	}
	if sub != nil {
		sub.queued.Add(-int64(len(c.data)))
	}
	if c.pic != nil {
		if data, _ := c.pic.answer(sub); data != nil {
			return append(batch, data...)
		}
	}
	return append(batch, c.data...)
}

func (d *Daemon) notifyPTYClosed(sessionID, ptyID string) bool {
	if holder := d.sessionHoldingPTY(ptyID); holder != nil {
		if holder.isPTYReplaced(ptyID) {
			return false
		}
		p := holder.GetPTY(ptyID)
		if p != nil && p.replaced.Load() {
			return false
		}
		if d.keepEndedAgent(holder, p, true) || p != nil && p.staysOpen() {
			return false
		}
		sessionID = holder.ID
	} else if d.manager != nil {
		if sess := d.manager.GetSessionByID(sessionID); sess != nil && sess.isPTYReplaced(ptyID) {
			return false
		}
	}
	debugLog("[DEBUG] notifyPTYClosed: sessionID=%s, ptyID=%s", shortID(sessionID), shortID(ptyID))
	d.awake.commandEvent()

	d.clientsMu.RLock()
	defer d.clientsMu.RUnlock()

	for _, cs := range d.clients {
		cs.mu.Lock()
		match := cs.sessionID == sessionID && cs.attached
		cs.mu.Unlock()
		if !match {
			continue
		}

		debugLog("[DEBUG] notifyPTYClosed: sending to client %s", cs.clientID)
		client := cs
		d.goTracked(func() {
			defer func() {
				if r := recover(); r != nil {
					logPrintf("PANIC in notifyPTYClosed send goroutine: %v\n%s", r, debug.Stack())
				}
			}()
			if err := d.sendMessage(client, MsgPTYClosed, &ClosePTYPayload{PTYID: ptyID}); err != nil {
				debugLog("[DEBUG] notifyPTYClosed: failed to send to client: %v", err)
			}
		})
	}
	return true
}

func (d *Daemon) sendMessage(cs *connState, msgType MessageType, payload any) error {
	msg, err := NewMessage(msgType, payload)
	if err != nil {
		return err
	}
	return d.sendEncoded(cs, msg)
}

func (d *Daemon) sendEncoded(cs *connState, msg *Message) error {
	return d.sendForAttach(cs, msg, 0)
}

func (d *Daemon) sendForAttach(cs *connState, msg *Message, seq uint64) error {
	cs.sendMu.LockSmall()
	if seq != 0 {
		cs.mu.Lock()
		current := cs.attached && cs.attachSeq == seq && cs.repliedSession == cs.sessionID
		cs.mu.Unlock()
		if !current {
			cs.sendMu.Unlock()
			return nil
		}
	}
	_ = cs.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	err := WriteMessage(cs.conn, msg)
	cs.sendMu.Unlock()
	if err != nil {
		cs.drop()
	}
	return err
}

func (d *Daemon) reply(cs *connState, req *Message, msgType MessageType, payload any) error {
	msg, err := NewMessage(msgType, payload)
	if err != nil {
		return err
	}
	return d.replyEncoded(cs, req, msg)
}

func (d *Daemon) replyEncoded(cs *connState, req, msg *Message) error {
	if req != nil {
		msg.ReqID = req.ReqID
	}
	if !d.requests.mayAnswer(cs.done) {
		return net.ErrClosed
	}
	return d.sendEncoded(cs, msg)
}

//go:noinline
func (d *Daemon) replyError(cs *connState, req *Message, code int, message string) error {
	return d.reply(cs, req, MsgError, &ErrorPayload{
		Code:    code,
		Message: message,
	})
}

func (d *Daemon) sendAttachReply(cs *connState, req *Message, payload *AttachedPayload) error {
	msg, err := NewMessage(MsgAttached, payload)
	if err != nil {
		return err
	}
	msg.ReqID = req.ReqID

	cs.sendMu.Lock()
	cs.mu.Lock()
	cs.attached = true
	cs.repliedSession = payload.SessionID
	cs.attachSnapshot = 0
	if payload.State != nil {
		cs.attachSnapshot = payload.State.SnapshotSeq
	}
	paneMarks := cs.paneMarks
	cs.mu.Unlock()
	_ = cs.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	err = WriteMessage(cs.conn, msg)
	cs.sendMu.Unlock()
	if paneMarks {
		if s := d.manager.GetSessionByID(payload.SessionID); s != nil {
			s.rearmPaneMarks()
		}
	}

	if err != nil {
		cs.drop()
	}
	return err
}

func (d *Daemon) resyncAfterAway(cs *connState, pty *PTY, sub *ptySubscriber) *ptySubscriber {
	pty.subscribersMu.Lock()
	if sub.pictures.Load() {
		pty.subscribersMu.Unlock()
		return sub
	}
	closed := dropQueued(sub)
	pty.subscribersMu.Unlock()
	if closed {
		return nil
	}
	pty.wakePacer()
	_ = pty.flushVT(d.ctx)
	state, _ := pty.frameState()
	if state == nil {
		return nil
	}
	if err := d.sendFrame(cs, pty.ID, state); err != nil {
		return nil
	}
	pty.subscribersMu.Lock()
	defer pty.subscribersMu.Unlock()
	if sub.pictures.Load() {
		return sub
	}
	sub.sent.Store(state.Seq)
	return pty.resumeFromFrameLocked(cs.clientID, sub, state.Seq)
}

func (d *Daemon) broadcastToSession(sessionID string, msgType MessageType, payload any, excludeClientID string) {
	if !d.sessionNeedsBroadcast(sessionID, msgType, excludeClientID) {
		return
	}
	msg, err := NewMessage(msgType, payload)
	if err != nil {
		debugLog("[DEBUG] broadcastToSession: encode: %v", err)
		return
	}
	var snapshot uint64
	if sync, ok := payload.(*StateSyncPayload); ok && sync.State != nil {
		snapshot = sync.State.SnapshotSeq
	}
	d.broadcastEncodedToSession(sessionID, msg, excludeClientID, snapshot)
}

func (d *Daemon) sessionNeedsBroadcast(sessionID string, msgType MessageType, excludeClientID string) bool {
	d.clientsMu.RLock()
	defer d.clientsMu.RUnlock()
	need := false
	for _, cs := range d.clients {
		cs.mu.Lock()
		member := cs.sessionID == sessionID && cs.isTUIClient && cs.clientID != excludeClientID
		if member {
			if msgType == MsgStateSync && !cs.attached {
				cs.missedStateSync = true
			} else if msgType == MsgStateSync && cs.attached && cs.away {
				cs.awayDirtyState = true
			} else {
				need = true
			}
		}
		cs.mu.Unlock()
	}
	return need
}

func (d *Daemon) broadcastEncodedToSession(sessionID string, msg *Message, excludeClientID string, snapshot uint64) bool {
	complete := true
	msgType := msg.Type
	d.clientsMu.RLock()
	defer d.clientsMu.RUnlock()

	for _, cs := range d.clients {
		cs.mu.Lock()
		member := cs.sessionID == sessionID && cs.isTUIClient && cs.clientID != excludeClientID
		match := member && cs.attached && (snapshot == 0 || snapshot >= cs.attachSnapshot)
		seq := cs.attachSeq
		if member && !match {
			complete = false
		}
		if member && !cs.attached && msgType == MsgStateSync {
			cs.missedStateSync = true
		}
		if match && cs.away && msgType == MsgStateSync {
			cs.awayDirtyState = true
			match = false
		}
		cs.mu.Unlock()
		if !match {
			continue
		}
		d.queueForAttach(cs, msg, "broadcastToSession", seq)
	}
	return complete
}

var broadcastSendHeld atomic.Pointer[func()]

var (
	statePushTestHoldOnce sync.Once
	statePushTestHoldVal  time.Duration
)

func statePushTestHold() time.Duration {
	statePushTestHoldOnce.Do(func() {
		statePushTestHoldVal = min(testknob.Millis("state_push_hold_ms"), time.Minute)
	})
	return statePushTestHoldVal
}

var (
	slowPaneStateOnce sync.Once
	slowPaneStateVal  time.Duration
)

func slowPaneState() time.Duration {
	slowPaneStateOnce.Do(func() {
		slowPaneStateVal = min(testknob.Millis("slow_pane_state_ms"), time.Minute)
	})
	return slowPaneStateVal
}

func (d *Daemon) sendInBroadcastOrder(cs *connState, msgType MessageType, payload any) error {
	msg, err := NewMessage(msgType, payload)
	if err != nil {
		return err
	}
	size := len(msg.Payload)
	ticket, ok := cs.takeBroadcastTicket(size)
	if !ok {
		cs.drop()
		return net.ErrClosed
	}
	defer cs.finishBroadcast(size)
	cs.awaitBroadcastTurn(ticket)
	return d.sendEncoded(cs, msg)
}

func (d *Daemon) queueBroadcast(cs *connState, msg *Message, what string) {
	d.queueForAttach(cs, msg, what, 0)
}

func (d *Daemon) queueForAttach(cs *connState, msg *Message, what string, seq uint64) {
	size := len(msg.Payload)
	ticket, ok := cs.takeBroadcastTicket(size)
	if !ok {
		cs.drop()
		return
	}
	client := cs
	started := d.goTracked(func() {
		defer client.finishBroadcast(size)
		defer func() {
			if r := recover(); r != nil {
				logPrintf("PANIC in %s send goroutine: %v\n%s", what, r, debug.Stack())
			}
		}()
		client.awaitBroadcastTurn(ticket)
		if hook := broadcastSendHeld.Load(); hook != nil {
			(*hook)()
		}
		if msg.Type == MsgStateSync {
			if hold := statePushTestHold(); hold > 0 {
				time.Sleep(hold)
			}
		}
		if err := d.sendForAttach(client, msg, seq); err != nil {
			debugLog("[DEBUG] %s: failed to send to client %s: %v", what, client.clientID, err)
		}
	})
	if !started {
		go func() {
			client.awaitBroadcastTurn(ticket)
			client.finishBroadcast(size)
		}()
	}
}
