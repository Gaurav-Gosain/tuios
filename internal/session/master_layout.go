package session

import (
	"errors"
	"maps"
	"slices"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/layout"
)

// MasterLayoutState is one workspace's master-stack shape.
type MasterLayoutState struct {
	// Position is the side the masters take: one of config.MasterPositions.
	Position string `json:"position,omitempty"`
	// Count is how many panes are masters.
	Count int `json:"count,omitzero"`
	// NoGrid keeps the masters at four or more panes while they are one pane
	// on the left, where the default is a grid. See layout.MasterParams.Grid.
	// The zero value of every field here is the layout as it was before the
	// field existed.
	NoGrid bool `json:"no_grid,omitzero"`
}

// MasterLayoutPayload is the body of MsgMasterLayout.
type MasterLayoutPayload struct {
	// PushOrigin and PushSeq name the op the way they name a state push, in
	// the same sequence, so the sender drops every state built before the op
	// landed. See LayoutTreePayload.
	PushOrigin string
	PushSeq    uint64
	Workspace  int
	Layout     MasterLayoutState
	// IfAbsent applies the op only when the workspace has no shape yet. A
	// client sends its configured default this way the first time it lays a
	// workspace out, so the first client to do so settles the shape and a
	// later one with another default adopts it instead of fighting over it.
	IfAbsent bool
}

const maxMasterLayouts = 64

func checkMasterLayout(state *SessionState, ws int, st MasterLayoutState) error {
	ok := ws >= 1 && ws <= state.workspaceBound()
	if IsScratchWorkspace(ws) {
		ok = countOnWorkspace(state, ws) > 0
	}
	if !ok {
		return errfmt.Errorf("workspace %d is out of range", ws)
	}
	if st.Count < config.MasterCountMin || st.Count > config.MasterCountMax || !slices.Contains(config.MasterPositions, st.Position) {
		return errfmt.Errorf("master layout %+v is not valid", st)
	}
	return nil
}

// RestoreMasterLayouts puts the saved master-stack shapes back on a session a
// restore just rebuilt. UpdateState keeps the daemon's own copy of the field
// (see retainDaemonExclusive), and a new session has none, so the restore
// cannot carry them in the state it pushes. An entry the session could not
// take from a client is dropped here too.
func (s *Session) RestoreMasterLayouts(saved map[int]MasterLayoutState) {
	if len(saved) == 0 {
		return
	}
	_ = s.mutateState(func(state *SessionState) error {
		exists := state.existingWorkspaces()
		next := make(map[int]MasterLayoutState, len(saved))
		for ws, st := range saved {
			if checkMasterLayout(state, ws, st) == nil && exists[ws] && len(next) < maxMasterLayouts {
				next[ws] = st
			}
		}
		if len(next) == 0 {
			return nil
		}
		state.WorkspaceMasterLayout = next
		return nil
	})
}

var errMasterLayoutSame = errors.New("master layout op changes nothing")

// ApplyMasterLayout applies one client's master-stack shape for one
// workspace. It reports whether the state changed; false with a nil error
// means the op changed nothing.
func (s *Session) ApplyMasterLayout(p *MasterLayoutPayload) (bool, error) {
	if p == nil {
		return false, nil
	}
	snap, err := s.mutateStateLocked(func(state *SessionState) error {
		s.notePushLocked(p.PushOrigin, p.PushSeq)
		if err := checkMasterLayout(state, p.Workspace, p.Layout); err != nil {
			return err
		}
		old, had := state.WorkspaceMasterLayout[p.Workspace]
		if had && (p.IfAbsent || old == p.Layout) {
			return errMasterLayoutSame
		}
		if !had && len(state.WorkspaceMasterLayout) >= maxMasterLayouts {
			return errfmt.Errorf("the session already holds %d master layouts", maxMasterLayouts)
		}
		next := maps.Clone(state.WorkspaceMasterLayout)
		if next == nil {
			next = make(map[int]MasterLayoutState, 1)
		}
		next[p.Workspace] = p.Layout
		state.WorkspaceMasterLayout = next
		s.noteTreeOpLocked(state.Version+1, p.PushOrigin, p.Workspace)
		return nil
	})
	switch {
	case errors.Is(err, errMasterLayoutSame):
		return false, nil
	case err != nil:
		return false, err
	}
	s.publishState(snap)
	return true, nil
}

func (d *Daemon) handleMasterLayout(cs *connState, msg *Message) error {
	sessionID := cs.currentSessionID()
	if sessionID == "" {
		return d.replyError(cs, msg, ErrCodeNotAttached, "not attached to any session")
	}
	session := d.manager.GetSessionByID(sessionID)
	if session == nil {
		return d.replyError(cs, msg, ErrCodeSessionNotFound, "session not found")
	}
	var p MasterLayoutPayload
	if err := msg.ParsePayload(&p); err != nil {
		return errfmt.Errorf("invalid master layout payload: %w", err)
	}
	d.notePushOrigin(cs, session, p.PushOrigin)
	applied, err := session.ApplyMasterLayout(&p)
	if err != nil {
		LogError("Refused a master layout from %s: %v", cs.clientID, err)
		session.NotePush(p.PushOrigin, p.PushSeq)
	}
	if applied {
		return nil
	}
	return d.sendMessage(cs, MsgStateSync, &StateSyncPayload{
		State:       session.GetState(),
		TriggerType: "reconcile",
	})
}

// SendMasterLayout sends one workspace's master-stack shape to the daemon as an
// op, numbered in the same sequence as the state pushes. See SendLayoutTree.
func (c *TUIClient) SendMasterLayout(ws int, st MasterLayoutState, ifAbsent bool) error {
	c.pushMu.Lock()
	defer c.pushMu.Unlock()
	seq := c.pushSeq.Load() + 1
	p := &MasterLayoutPayload{PushSeq: seq, Workspace: ws, Layout: st, IfAbsent: ifAbsent}
	if origin := c.pushOrigin.Load(); origin != nil {
		p.PushOrigin = *origin
	}
	msg, err := NewMessage(MsgMasterLayout, p)
	if err != nil {
		return err
	}
	if err := c.send(msg); err != nil {
		return err
	}
	c.pushSeq.Store(seq)
	return nil
}

func cloneMasterSplits(m map[int]layout.MasterSplits) map[int]layout.MasterSplits {
	if m == nil {
		return nil
	}
	out := make(map[int]layout.MasterSplits, len(m))
	for ws, sp := range m {
		out[ws] = sp.Clone()
	}
	return out
}
