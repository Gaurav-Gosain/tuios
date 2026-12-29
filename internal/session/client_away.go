package session

import (
	"bytes"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

func (sub *ptySubscriber) isAwayPaused() bool {
	a := sub.away.Load()
	return a != nil && a.Load() && sub.frames.Load() && !sub.pictures.Load()
}

func (p *PTY) pauseAway(sub *ptySubscriber, lost bool) (paused, closed bool) {
	p.subscribersMu.Lock()
	defer p.subscribersMu.Unlock()
	if !sub.isAwayPaused() {
		return false, false
	}
	dropped, closed := dropQueuedCount(sub)
	if lost || dropped > 0 {
		sub.awaySkipped.Store(true)
	}
	return true, closed
}

func (p *PTY) picturesFor(segs []gfxSeg, saw bool) bool {
	readers := false
	for _, sub := range p.subscribers {
		if sub.away.Load() != nil && !sub.pictures.Load() {
			readers = true
			break
		}
	}
	if !readers || saw {
		return readers
	}
	for _, sg := range segs {
		if hasSixelStart(sg.b) {
			return true
		}
	}
	return false
}

func hasSixelStart(b []byte) bool {
	for i := 1; i < len(b); {
		j := bytes.IndexByte(b[i:], 'P')
		if j < 0 {
			return false
		}
		k := i + j
		if b[k-1] == 0x1b {
			return true
		}
		i = k + 1
	}
	return false
}

func (p *PTY) keepPictures() {
	var before *TerminalState
	for _, sub := range p.subscribers {
		if !sub.isAwayPaused() && !sub.awaySkipped.Load() {
			continue
		}
		p.subscribersMu.RUnlock()
		_ = p.flushVT(p.ctx)
		before, _ = p.frameState()
		p.subscribersMu.RLock()
		break
	}
	for _, sub := range p.subscribers {
		if sub.away.Load() == nil || sub.pictures.Swap(true) || !sub.awaySkipped.Load() {
			continue
		}
		sub.open, sub.lastFrame, sub.latest = nil, nil, nil
		sub.passFrame = false
		sub.gapped.Store(before == nil || !sub.out.Push(ptyChunk{screen: before}))
	}
}

func (sub *ptySubscriber) markAwaySkipped() {
	sub.awaySkipped.Store(true)
	if !sub.isAwayPaused() {
		sub.out.Signal()
	}
}

// ClientAwayPayload is the body of MsgClientAway.
type ClientAwayPayload struct {
	Away bool `json:"away"`
}

func (cs *connState) awayWait() <-chan struct{} {
	cs.mu.Lock()
	ch := cs.awayCh
	cs.mu.Unlock()
	return ch
}

func clearsAway(mt MessageType) bool {
	switch mt {
	case MsgInput, MsgResize, MsgAttach, MsgCreatePTY, MsgClosePTY,
		MsgClientActivity, MsgTypeAtPrompt, MsgUpdateState, MsgLayoutTree,
		MsgMasterLayout, MsgScrollColumns, MsgSidebarVisibility,
		MsgSessionUsed, MsgSubscribePTY, MsgGetTerminalState, MsgReadHistory,
		MsgExecuteCommand, MsgPTYLag, MsgPTYFrameDrawn, MsgPTYGraphicsTaken:
		return true
	}
	return false
}

func (d *Daemon) noteClientActive(cs *connState) {
	if !cs.awayFlag.Load() {
		return
	}
	d.setClientAway(cs, false)
}

func (d *Daemon) handleClientAway(cs *connState, msg *Message) error {
	var p ClientAwayPayload
	if err := msg.ParsePayload(&p); err != nil {
		return errfmt.Errorf("invalid client away payload: %w", err)
	}
	d.setClientAway(cs, p.Away)
	return nil
}

func (d *Daemon) setClientAway(cs *connState, away bool) {
	var (
		wakeCh       chan struct{}
		wakeSubs     []*ptySubscriber
		dirtyState   bool
		dirtyListing bool
		dirtyHosts   bool
		sessionID    string
		attachSeq    uint64
	)
	cs.mu.Lock()
	was := cs.away
	cs.away = away
	cs.awayFlag.Store(away)
	if away && !was {
		cs.awayCh = make(chan struct{})
	} else if !away && was {
		wakeCh = cs.awayCh
		cs.awayCh = nil
		for _, sub := range cs.ptySubscriptions {
			if sub != nil && sub.awaySkipped.Load() {
				wakeSubs = append(wakeSubs, sub)
			}
		}
		dirtyState = cs.awayDirtyState && cs.attached && cs.sessionID != ""
		dirtyListing = cs.awayDirtyListing && cs.attached && cs.listingPush
		dirtyHosts = cs.awayDirtyHosts && cs.attached
		sessionID, attachSeq = cs.sessionID, cs.attachSeq
		cs.awayDirtyState = false
		cs.awayDirtyListing = false
		cs.awayDirtyHosts = false
	}
	cs.mu.Unlock()

	if wakeCh != nil {
		close(wakeCh)
	}
	for _, sub := range wakeSubs {
		sub.out.Signal()
	}
	if !away && was {
		d.flushAwayReturn(cs, sessionID, attachSeq, dirtyState, dirtyListing, dirtyHosts)
	}
}

func (d *Daemon) flushAwayReturn(cs *connState, sessionID string, attachSeq uint64, dirtyState, dirtyListing, dirtyHosts bool) {
	if dirtyState {
		if sess := d.manager.GetSessionByID(sessionID); sess != nil {
			if msg, err := NewMessage(MsgStateSync, &StateSyncPayload{
				State:       sess.GetState(),
				TriggerType: "away_return",
			}); err == nil {
				d.queueForAttach(cs, msg, "awayReturnStateSync", attachSeq)
			}
		}
	}
	if dirtyListing {
		if msg, err := NewMessage(MsgSessionsChanged, nil); err == nil {
			d.queueBroadcast(cs, msg, "awayReturnSessionsChanged")
		}
	}
	if dirtyHosts {
		if msg, err := NewMessage(MsgHostsChanged, &HostsChangedPayload{}); err == nil {
			d.queueBroadcast(cs, msg, "awayReturnHostsChanged")
		}
	}
}
