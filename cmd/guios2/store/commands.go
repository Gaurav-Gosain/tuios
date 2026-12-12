package store

import (
	"encoding/json"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/layout"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

// Select shows the session id on the stage.
func (st *Store) Select(id string) {
	if st.sessions[id] == nil {
		return
	}
	st.chose = true
	st.Selected.Set(id)
	st.reportView()
}

// FocusPane moves the focus to a pane of a session.
func (st *Store) FocusPane(session, pane string) {
	if s := st.sessions[session]; s != nil {
		s.Focus.Set(pane)
	}
	st.sendThen("focus", proto.FocusParams{Session: session, Pane: pane}, nil)
}

// Zoom has the pane fill the stage, or its tile again when it does.
func (st *Store) Zoom(session, pane string) {
	st.sendThen("zoom", proto.FocusParams{Session: session, Pane: pane}, nil)
}

// ShowWorkspace shows the workspace n of a session.
func (st *Store) ShowWorkspace(session string, n int) {
	st.sendThen("workspace", proto.WorkspaceParams{Session: session, Workspace: n}, nil)
}

// Arrange runs a layout op of the daemon (proto.ArrangeParams names them).
func (st *Store) Arrange(p proto.ArrangeParams) {
	st.sendThen("arrange", p, nil)
}

// DragSplit moves the split at path of a session's tree to ratio while a
// drag runs. The stage follows at once. The daemon hears of it when the
// drag ends with EndDrag.
func (st *Store) DragSplit(session, path string, ratio float64) {
	s := st.sessions[session]
	if s == nil {
		return
	}
	st.dragging[session] = true
	s.Layout.Set(layout.WithRatio(s.Layout.Peek(), path, ratio))
}

// EndDrag ends a drag of the split sp and sends the ratio it ended at.
func (st *Store) EndDrag(session string, sp layout.Split, ratio float64) {
	delete(st.dragging, session)
	if sp.A == "" || sp.B == "" {
		return
	}
	st.Arrange(proto.ArrangeParams{Session: session, Op: "split.ratio", Pane: sp.A, Target: sp.B, Ratio: layout.Ratio(ratio)})
}

// SetMasterShare sets the masters' share of a master-stack layout.
func (st *Store) SetMasterShare(session string, m layout.Master, share float64) {
	ratio := layout.Ratio(share)
	if !m.Before {
		ratio = 1 - ratio
	}
	st.Arrange(proto.ArrangeParams{Session: session, Op: "master.ratio", Ratio: ratio})
}

// Split makes a pane beside pane in direction: right, down, left or up, or
// "" for the daemon's choice. An empty pane splits the session's focus.
func (st *Store) Split(session, pane, direction string) {
	at := pane
	if at == "" {
		at = session
	}
	st.sendThen("split", proto.CreateParams{Split: at, Direction: direction}, nil)
}

// ClosePane closes a pane and ends its program.
func (st *Store) ClosePane(pane string) {
	st.sendThen("pane.close", proto.IDParams{ID: pane}, nil)
}

// PasteBuffer pastes the newest paste buffer of session into pane. done
// hears the daemon's answer on another goroutine, and may be nil.
func (st *Store) PasteBuffer(session, pane string, done func(error)) {
	st.sendThen("verb", proto.VerbParams{Verb: "paste-buffer", Session: session, Args: map[string]any{"window": pane}}, done)
}

// Capture reads the text of pane with the commands the shell marked
// (verb capture-pane), the last commands of them and lines of text. done
// hears the daemon's answer on another goroutine.
func (st *Store) Capture(session, pane string, commands, lines int, done func(raw json.RawMessage, err error)) {
	c, ok := st.cmd.(interface {
		Call(method string, params, out any) error
	})
	if !ok {
		done(nil, errNotConnected)
		return
	}
	go func() {
		var raw json.RawMessage
		err := c.Call("verb", proto.VerbParams{Verb: "capture-pane", Session: session,
			Args: map[string]any{"window": pane, "commands": commands, "lines": lines}}, &raw)
		done(raw, err)
	}()
}

// SetBuffer keeps text as the newest paste buffer of session.
func (st *Store) SetBuffer(session, text string) {
	if text != "" {
		st.sendThen("verb", proto.VerbParams{Verb: "set-buffer", Session: session, Args: map[string]any{"data": text}}, nil)
	}
}

// MovePane moves a pane of a session to the workspace n.
func (st *Store) MovePane(session, pane string, n int) {
	st.sendThen("workspace", proto.WorkspaceParams{Session: session, Pane: pane, Workspace: n}, nil)
}

// SetPage tells the daemon the page a browser pane shows.
func (st *Store) SetPage(pane, url, title string) {
	st.sendThen("pane.page", proto.PageParams{ID: pane, URL: url, Title: title}, nil)
}
