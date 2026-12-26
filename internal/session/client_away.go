package session

import (
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

func (sub *ptySubscriber) isAwayPaused() bool {
	a := sub.away.Load()
	return a != nil && a.Load() && sub.frames.Load()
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

func (d *Daemon) handleClientAway(cs *connState, msg *Message) error {
	var p ClientAwayPayload
	if err := msg.ParsePayload(&p); err != nil {
		return errfmt.Errorf("invalid client away payload: %w", err)
	}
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
	cs.away = p.Away
	cs.awayFlag.Store(p.Away)
	if p.Away && !was {
		cs.awayCh = make(chan struct{})
	} else if !p.Away && was {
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
	if !p.Away && was {
		d.flushAwayReturn(cs, sessionID, dirtyState, dirtyListing, dirtyHosts)
	}
	return nil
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
