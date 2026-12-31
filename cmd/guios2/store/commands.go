package store

import (
	"encoding/json"
	"slices"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/layout"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

// Select shows the session id on the stage.
func (st *Store) Select(id string) {
	if st.sessions[id] == nil || st.sessions[id].Offline.Peek() {
		return
	}
	if st.Selected.Peek() != id {
		st.cancelCreate()
		st.opening = nil
	}
	st.WaitingHost.Set("")
	st.WaitingSession.Set("")
	st.Restoring.Set(false)
	st.chose = true
	st.Selected.Set(id)
	st.reportView()
	st.savePlace()
}

// StopWaiting leaves the disconnected session at the user's request.
func (st *Store) StopWaiting() {
	st.Restoring.Set(false)
	st.WaitingHost.Set("")
	st.WaitingSession.Set("")
	for _, id := range st.Sessions.Peek() {
		if !st.sessions[id].Offline.Peek() {
			st.Select(id)
			return
		}
	}
}

// ShowPane moves the focus to a pane the person asked for by name or by key.
// In the scrolling layout it also brings the whole column on the stage.
func (st *Store) ShowPane(session, pane string) {
	st.FocusPane(session, pane)
	st.RevealColumn(session, pane)
}

// RevealColumn brings the whole column of a tiled pane on the stage in the
// scrolling layout. Other layouts have nothing to reveal.
func (st *Store) RevealColumn(session, pane string) {
	s := st.sessions[session]
	if s == nil || s.Offline.Peek() || s.LayoutMode.Peek() != "scrolling" {
		return
	}
	if a := s.Arrange.Peek(); a != nil && slices.Contains(a.Float, pane) {
		return
	}
	st.Arrange(proto.ArrangeParams{Session: session, Op: "scroll.show", Pane: pane})
}

// FocusPane moves the focus to a pane of a session.
func (st *Store) FocusPane(session, pane string) {
	if s := st.sessions[session]; s != nil {
		if s.Offline.Peek() {
			return
		}
		st.cancelInput(session)
		s.Focus.Set(pane)
		st.savePlace()
	}
	st.change(session, "focus", proto.FocusParams{Session: session, Pane: pane}, nil)
}

// LastPane returns to the previous pane in the session, even on another workspace.
func (st *Store) LastPane(session string) {
	s := st.Session(session)
	if s == nil {
		return
	}
	p := st.Pane(s.previousPane)
	if p != nil && p.Session == session && p.ID != s.Focus.Peek() {
		st.FocusPane(session, p.ID)
	}
}

// Zoom has the pane fill the stage, or its tile again when it does.
func (st *Store) Zoom(session, pane string) {
	st.change(session, "zoom", proto.FocusParams{Session: session, Pane: pane}, nil)
	st.RevealColumn(session, pane)
}

// ShowWorkspace shows the workspace n of a session.
func (st *Store) ShowWorkspace(session string, n int) {
	st.change(session, "workspace", proto.WorkspaceParams{Session: session, Workspace: n}, nil)
}

// SetGrid tells the daemon connections how many cells the pane area holds.
// The daemon lays out a session in this box while no terminal client shows it.
func (st *Store) SetGrid(cols, rows int) {
	p := proto.GridParams{Cols: cols, Rows: rows}
	if cols < 4 || rows < 2 || st.grid == p {
		return
	}
	st.grid = p
	st.sendGrid(st.cmd)
	for _, c := range st.hostCmd {
		st.sendGrid(c)
	}
}

// Grid is the pane area last sent with SetGrid.
func (st *Store) Grid() (cols, rows int) { return st.grid.Cols, st.grid.Rows }

func (st *Store) sendGrid(c Commander) {
	if c != nil && st.grid.Cols > 0 {
		c.Go("grid", st.grid, nil)
	}
}

// Arrange runs a layout op of the daemon (proto.ArrangeParams names them).
func (st *Store) Arrange(p proto.ArrangeParams) {
	st.change(p.Session, "arrange", p, nil)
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
	st.draggingSig.Set(session)
	s.Layout.Set(layout.WithRatio(s.Layout.Peek(), path, ratio))
}

// EndDrag ends a drag of the split sp and sends the ratio it ended at.
func (st *Store) EndDrag(session string, sp layout.Split, ratio float64) {
	delete(st.dragging, session)
	if st.draggingSig.Peek() == session {
		st.draggingSig.Set("")
	}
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
	st.SplitWith(proto.CreateParams{Split: at, Direction: direction}, nil)
}

// SplitWith creates a pane using explicit CreateParams (such as root splits,
// browser panes, or reopening a closed pane).
func (st *Store) SplitWith(p proto.CreateParams, done func(error)) {
	s := st.sessions[p.Split]
	if target := st.panes[p.Split]; target != nil {
		s = st.sessions[target.Session]
	}
	if s == nil || len(s.Panes.Peek()) == 0 {
		st.sendTo(p.Split, "split", p, done)
		return
	}
	preview := p
	if preview.Split == s.ID {
		preview.Split = s.Focus.Peek()
	}
	s.PendingSplit.Set(&preview)
	post := st.Post
	if cl, ok := st.cmdForSession(s.ID).(interface {
		SplitPane(proto.CreateParams) (string, error)
	}); ok && p.URL == "" && post != nil {
		pending := &splitInput{session: s.ID, preview: &preview}
		st.opening = pending
		go func() {
			id, err := cl.SplitPane(p)
			post(func() {
				if st.opening != pending {
					return
				}
				if err != nil || id == "" {
					st.CancelSplit(s, &preview)
					return
				}
				pending.target = id
				st.FlushSplit(id)
			})
			if done != nil {
				done(err)
			}
		}()
		return
	}
	st.sendTo(p.Split, "split", p, func(err error) {
		if err != nil {
			clearPreview := func() {
				if s.PendingSplit.Peek() == &preview {
					s.PendingSplit.Set(nil)
				}
			}
			if post != nil {
				post(clearPreview)
			} else {
				clearPreview()
			}
		}
		if done != nil {
			done(err)
		}
	})
}

// ClosePane closes a pane and ends its program, remembering its folder and URL
// so the user can reopen it in the same session.
func (st *Store) ClosePane(pane string) {
	if p := st.panes[pane]; p != nil {
		d := p.Data.Peek()
		if st.lastClosed == nil {
			st.lastClosed = map[string]proto.CreateParams{}
		}
		st.lastClosed[p.Session] = proto.CreateParams{
			Split: p.Session,
			Dir:   d.WorkDir(),
			URL:   d.URL,
		}
	}
	if p := st.panes[pane]; p != nil {
		st.change(p.Session, "pane.close", proto.IDParams{ID: pane}, nil)
	} else {
		st.sendTo(pane, "pane.close", proto.IDParams{ID: pane}, nil)
	}
}

// LastClosedPane returns the most recently closed pane parameters for session.
func (st *Store) LastClosedPane(session string) (proto.CreateParams, bool) {
	if st.lastClosed == nil {
		return proto.CreateParams{}, false
	}
	p, ok := st.lastClosed[session]
	return p, ok
}

// ClearLastClosedPane clears the saved reopen entry for session.
func (st *Store) ClearLastClosedPane(session string) {
	delete(st.lastClosed, session)
}

// SwapPanes swaps pane and target inside session.
func (st *Store) SwapPanes(session, pane, target string) {
	if pane == "" || target == "" || pane == target {
		return
	}
	st.Arrange(proto.ArrangeParams{Session: session, Op: "swap", Pane: pane, Target: target})
}

// ResizePane nudges the enclosing split boundary for pane along dir
// ("left", "right", "up", or "down").
func (st *Store) ResizePane(session, pane, dir string) {
	s := st.sessions[session]
	if s == nil || pane == "" {
		return
	}
	l := s.Layout.Peek()
	if l == nil {
		return
	}
	wantRow := dir == "left" || dir == "right"
	split := findEnclosingSplit(l, pane, wantRow)
	if split == nil || split.A == nil || split.B == nil {
		return
	}
	pa, pb := split.A.Panes(), split.B.Panes()
	if len(pa) == 0 || len(pb) == 0 {
		return
	}
	target := st.Pane(pane)
	if target == nil {
		return
	}
	data := target.Data.Peek()
	size, step := data.Cols, 2
	if !wantRow {
		size, step = data.Rows, 1
	}
	if size < 1 {
		return
	}
	if dir == "left" || dir == "up" {
		step = -step
	}
	share := split.Ratio
	if !containsPane(split.A, pane) {
		share = 1 - share
	}
	next := layout.Ratio(split.Ratio + float64(step)*share/float64(size))
	st.Arrange(proto.ArrangeParams{Session: session, Op: "split.ratio", Pane: pa[0], Target: pb[0], Ratio: next})
}

// ResizePaneHalf resets the enclosing split along wantRow (true for width,
// false for height) to 50%.
func (st *Store) ResizePaneHalf(session, pane string, wantRow bool) {
	s := st.sessions[session]
	if s == nil || pane == "" {
		return
	}
	l := s.Layout.Peek()
	if l == nil {
		return
	}
	split := findEnclosingSplit(l, pane, wantRow)
	if split == nil || split.A == nil || split.B == nil {
		return
	}
	pa, pb := split.A.Panes(), split.B.Panes()
	if len(pa) == 0 || len(pb) == 0 {
		return
	}
	st.Arrange(proto.ArrangeParams{Session: session, Op: "split.ratio", Pane: pa[0], Target: pb[0], Ratio: 0.5})
}

func findEnclosingSplit(l *proto.Layout, pane string, wantRow bool) *proto.Layout {
	if l == nil || l.Leaf() {
		return nil
	}
	var deeper *proto.Layout
	if l.A != nil && containsPane(l.A, pane) {
		deeper = findEnclosingSplit(l.A, pane, wantRow)
	} else if l.B != nil && containsPane(l.B, pane) {
		deeper = findEnclosingSplit(l.B, pane, wantRow)
	} else {
		return nil
	}
	if deeper != nil {
		return deeper
	}
	if l.Row == wantRow {
		return l
	}
	return nil
}

func containsPane(l *proto.Layout, pane string) bool {
	if l == nil {
		return false
	}
	if l.Leaf() {
		return l.Pane == pane
	}
	return containsPane(l.A, pane) || containsPane(l.B, pane)
}

// MoveSessionProject moves session to another project/space.
func (st *Store) MoveSessionProject(session, project string, done func(error)) {
	if s := st.sessions[session]; s != nil {
		s.Project.Set(project)
	}
	st.sendTo(session, "move", proto.MoveParams{ID: session, Project: project, Index: -1}, done)
}

// RenameProject renames a project/space across its sessions.
func (st *Store) RenameProject(project, name string, done func(error)) {
	st.sendThen("project.rename", proto.ProjectParams{ID: project, Name: name}, done)
}

// PasteBuffer pastes the newest paste buffer of session into pane. done
// hears the daemon's answer on another goroutine, and may be nil.
func (st *Store) PasteBuffer(session, pane string, done func(error)) {
	st.sendTo(session, "verb", proto.VerbParams{Verb: "paste-buffer", Session: session, Args: map[string]any{"window": pane}}, done)
}

// Capture reads the text of pane with the commands the shell marked
// (verb capture-pane), the last commands of them and lines of text. done
// hears the daemon's answer on another goroutine.
func (st *Store) Capture(session, pane string, commands, lines int, done func(raw json.RawMessage, err error)) {
	c, ok := st.cmdForSession(session).(interface {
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
		st.sendTo(session, "verb", proto.VerbParams{Verb: "set-buffer", Args: map[string]any{"data": text}}, nil)
	}
}

// MovePane moves a pane of a session to the workspace n.
func (st *Store) MovePane(session, pane string, n int) {
	st.change(session, "workspace", proto.WorkspaceParams{Session: session, Pane: pane, Workspace: n}, nil)
}

// MovePaneAndFollow moves the pane and selects its destination workspace.
func (st *Store) MovePaneAndFollow(session, pane string, n int) {
	st.change(session, "workspace", proto.WorkspaceParams{Session: session, Pane: pane, Workspace: n, Follow: true}, nil)
}

// SetPage tells the daemon the page a browser pane shows.
func (st *Store) SetPage(pane, url, title string) {
	st.sendTo(pane, "pane.page", proto.PageParams{ID: pane, URL: url, Title: title}, nil)
}
