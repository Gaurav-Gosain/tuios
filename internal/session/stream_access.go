package session

import (
	"encoding/json"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

type streamAccess struct {
	d       *Daemon
	cs      *connState
	a       admission
	changed <-chan struct{}
}

func (d *Daemon) holdStream(cs *connState, a admission) {
	if cs == nil {
		return
	}
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if cs.pendingStream != nil {
		cs.pendingStream.access = d.streamAccess(cs, a)
	}
}

func (d *Daemon) streamAccess(cs *connState, a admission) *streamAccess {
	if len(a.params) > 0 {
		m := map[string]json.RawMessage{}
		_ = jsonx.Unmarshal(a.params, &m)
		delete(m, "hosts")
		a.params = mustJSON(m)
	}
	s := &streamAccess{d: d, cs: cs, a: a}
	_, s.changed = d.manager.rights.watch()
	return s
}

func (s *streamAccess) changes() <-chan struct{} {
	if s == nil {
		return nil
	}
	return s.changed
}

func (s *streamAccess) lost() *verbError {
	if s == nil {
		return nil
	}
	person := !s.cs.viaLink && s.cs.scope.Load() == nil && s.cs.paneView.Load() == nil
	if s.d.manager.rights.n.Load() == s.a.rights && (person || time.Since(s.a.at) < accessRecheckAfter) {
		return nil
	}
	s.a.at = time.Now()
	s.a.rights, s.changed = s.d.manager.rights.watch()
	verr := s.d.refusalNow(s.cs, s.a)
	if verr != nil {
		LogBasic("The event stream of client %s ended: %s", s.cs.clientID, verr.Message)
		verr = hintedVerbError(verr.Code, "The access changed, and this event stream ended. "+verr.Message, verr.Hint)
	}
	return verr
}

func (d *Daemon) endStream(cs *connState, sub *eventSub) bool {
	verr := sub.access.lost()
	if verr == nil {
		return false
	}
	d.finishStream(cs, EndedAccess, verr.Message)
	return true
}

func (d *Daemon) finishStream(cs *connState, reason, body string) {
	_ = d.writeEventLine(cs, &streamEvent{Type: EventSubscriptionEnded, Reason: reason, Body: body, BootID: d.events.bootIdentity()})
	cs.drop()
}
