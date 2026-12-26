package session

import (
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

func (sub *ptySubscriber) isAwayPaused() bool {
	a := sub.away.Load()
	return a != nil && a.Load() && sub.frames.Load()
}

// markAwaySkipped records that output or a resize was skipped while away, then
// re-checks isAwayPaused. This store-load barrier pairs with setClientAway
// (awayFlag.Store(false) followed by awaySkipped.Load()) so a concurrent return
// can never miss waking the subscriber stream.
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

// clearsAway reports whether a client message proves a live user or window is
// actively interacting on this connection, so a stale away flag must be
// cleared immediately instead of leaving the client looking at an old screen.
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
		sessionID = cs.sessionID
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
		d.flushAwayReturn(cs, sessionID, dirtyState, dirtyListing, dirtyHosts)
	}
}

func (d *Daemon) flushAwayReturn(cs *connState, sessionID string, dirtyState, dirtyListing, dirtyHosts bool) {
	if dirtyState {
		if sess := d.manager.GetSessionByID(sessionID); sess != nil {
			if msg, err := NewMessage(MsgStateSync, &StateSyncPayload{
				State:       sess.GetState(),
				TriggerType: "away_return",
			}); err == nil {
				d.queueBroadcast(cs, msg, "awayReturnStateSync")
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
