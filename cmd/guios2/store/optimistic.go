package store

import (
	"slices"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/layout"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

type change struct {
	method string
	params any
	done   func(error)
}

type syncedCommander interface {
	GoSynced(string, any, func(error))
}

func (st *Store) change(id, method string, params any, done func(error)) {
	s := st.sessions[id]
	if s == nil || s.Offline.Peek() || st.cmdForSession(id) == nil {
		if done != nil {
			done(errNotConnected)
		} else if st.Notify != nil {
			st.Notify("The session is offline. Reconnect and try again.")
		}
		return
	}
	op := &change{method, params, done}
	s.pending = append(s.pending, op)
	st.preview(s, op)
	if len(s.pending) == 1 {
		st.submit(s)
	}
}

func (st *Store) submit(s *Session) {
	op := s.pending[0]
	cmd := st.cmdForSession(s.ID)
	synced, ok := cmd.(syncedCommander)
	post := st.Post
	finish := func(err error) {
		apply := func() {
			if st.sessions[s.ID] != s || len(s.pending) == 0 || s.pending[0] != op {
				return
			}
			s.pending = slices.Delete(s.pending, 0, 1)
			if ok || err != nil {
				d := s.Data.Peek()
				st.display(s, &d)
				for _, next := range s.pending {
					st.preview(s, next)
				}
			}
			if err != nil && st.Notify != nil && op.done == nil {
				st.Notify(err.Error())
			}
			if len(s.pending) > 0 {
				st.submit(s)
			}
		}
		if post != nil {
			post(apply)
		} else {
			apply()
		}
		if op.done != nil {
			op.done(err)
		}
	}
	if ok {
		synced.GoSynced(op.method, op.params, finish)
	} else {
		cmd.Go(op.method, op.params, finish)
	}
}

func (st *Store) zoomFollows(s *Session, pane string) {
	if z := s.Zoomed.Peek(); z != "" && z != pane && (st.Rules == nil || st.Rules.ZoomFollowsFocus) {
		s.Zoomed.Set(pane)
	}
}

func (st *Store) preview(s *Session, op *change) {
	switch p := op.params.(type) {
	case proto.FocusParams:
		if !slices.Contains(s.Panes.Peek(), p.Pane) {
			return
		}
		if op.method == "focus" {
			s.Focus.Set(p.Pane)
			s.Box.Set("")
			s.Arrange.Set(raised(s.Arrange.Peek(), p.Pane))
			st.zoomFollows(s, p.Pane)
			return
		}
		if s.Zoomed.Peek() == p.Pane {
			s.Zoomed.Set("")
		} else {
			s.Zoomed.Set(p.Pane)
		}
	case proto.ArrangeParams:
		if p.Op == "rect" || p.Op == "snap" {
			if next := placed(s.Arrange.Peek(), p.Pane, p, s.LayoutMode.Peek() == modeFloating); next != nil {
				s.Arrange.Set(next)
			}
			return
		}
		tree := s.Layout.Peek()
		if tree == nil {
			return
		}
		switch p.Op {
		case "swap":
			s.Layout.Set(tree.Swap(p.Pane, p.Target))
		case "move":
			if containsPane(tree, p.Pane) {
				s.Layout.Set(tree.Move(p.Pane, p.Target, p.Mode))
			}
		case "equalize", "split.ratio":
			tree = tree.Clone()
			adjust(tree, p)
			s.Layout.Set(tree)
		}
	case proto.RenameParams:
		s.Name.Set(p.Name)
	case proto.NameWorkspaceParams:
		ws := slices.Clone(s.Workspaces.Peek())
		for i := range ws {
			if ws[i].N == p.Workspace {
				ws[i].Name = p.Name
			}
		}
		s.Workspaces.Set(ws)
	case proto.IDParams:
		removeTile(s, p.ID)
		if len(s.Panes.Peek()) == 0 && st.inBox(s.ID) {
			if under := st.Under(s.ID); under != nil && under.Box.Peek() == s.ID {
				under.Box.Set("")
			}
		}
	case proto.WorkspaceParams:
		if p.Pane == "" || p.Follow {
			s.Box.Set("")
		}
		if p.Pane != "" {
			if p.Workspace == s.Workspace.Peek() {
				return
			}
			removeTile(s, p.Pane)
			ws := slices.Clone(s.Workspaces.Peek())
			i := slices.IndexFunc(ws, func(w proto.Workspace) bool { return w.N == p.Workspace })
			if i < 0 {
				ws = append(ws, proto.Workspace{N: p.Workspace})
				i = len(ws) - 1
			}
			dst := &ws[i]
			if !slices.Contains(dst.PaneIDs, p.Pane) {
				if dst.Layout == nil && len(dst.PaneIDs) == 1 {
					dst.Layout = &proto.Layout{Pane: dst.PaneIDs[0]}
				}
				if dst.Layout != nil {
					dst.Layout = dst.Layout.Split(dst.Layout.Panes()[0], p.Pane, "right", .5)
				}
				dst.Panes++
				dst.PaneIDs = append(slices.Clone(dst.PaneIDs), p.Pane)
			}
			if p.Follow {
				dst.Focus = p.Pane
			}
			s.Workspaces.Set(ws)
			if !p.Follow {
				return
			}
		}
		st.switchWorkspace(s, p.Workspace)
	}
}

func adjust(t *proto.Layout, p proto.ArrangeParams) {
	if t == nil || t.Leaf() {
		return
	}
	if p.Op == "equalize" {
		t.Ratio = .5
	} else if containsPane(t.A, p.Pane) && containsPane(t.B, p.Target) {
		t.Ratio = layout.Ratio(p.Ratio)
		return
	}
	adjust(t.A, p)
	adjust(t.B, p)
}

func columnLeft(s *Session, id string) string {
	a := s.Arrange.Peek()
	if a == nil || s.LayoutMode.Peek() != "scrolling" || slices.Contains(a.Float, id) {
		return ""
	}
	gone, ok := a.Rects[id]
	if !ok {
		return ""
	}
	best, first := "", ""
	for _, p := range s.Panes.Peek() {
		r, ok := a.Rects[p]
		if !ok || p == id || slices.Contains(a.Float, p) {
			continue
		}
		if r.X == gone.X {
			return p
		}
		if r.X < gone.X && (best == "" || r.X > a.Rects[best].X) {
			best = p
		}
		if first == "" || r.X < a.Rects[first].X {
			first = p
		}
	}
	if best == "" {
		return first
	}
	return best
}

func removeTile(s *Session, id string) {
	ids := s.Panes.Peek()
	i := slices.Index(ids, id)
	if i < 0 {
		return
	}
	ids = slices.Delete(slices.Clone(ids), i, i+1)
	s.Panes.Set(ids)
	s.Layout.Set(s.Layout.Peek().Remove(id))
	if s.Zoomed.Peek() == id {
		s.Zoomed.Set("")
	}
	if s.Focus.Peek() == id {
		focus := ""
		if len(ids) > 0 {
			focus = ids[min(i, len(ids)-1)]
		}
		if near := columnLeft(s, id); near != "" {
			focus = near
		}
		s.Focus.Set(focus)
	}
	ws := slices.Clone(s.Workspaces.Peek())
	for i := range ws {
		if ws[i].N == s.Workspace.Peek() {
			ws[i].Panes = max(0, ws[i].Panes-1)
			ws[i].PaneIDs, ws[i].Focus, ws[i].Layout = ids, s.Focus.Peek(), s.Layout.Peek()
		}
	}
	s.Workspaces.Set(ws)
}

func (st *Store) switchWorkspace(s *Session, n int) {
	if n == s.Workspace.Peek() {
		return
	}
	var dst proto.Workspace
	ws := slices.Clone(s.Workspaces.Peek())
	for i, w := range ws {
		if w.N == n {
			dst = w
		}
		if w.N == s.Workspace.Peek() {
			ws[i].Layout, ws[i].Focus = s.Layout.Peek(), s.Focus.Peek()
		}
	}
	ids := dst.PaneIDs
	if len(ids) == 0 && dst.Layout != nil {
		ids = dst.Layout.Panes()
	}
	if len(ids) == 0 && dst.Panes > dst.Minimized {
		return
	}
	for _, id := range ids {
		if st.panes[id] == nil {
			return
		}
	}
	focus := dst.Focus
	if !slices.Contains(ids, focus) && len(ids) > 0 {
		focus = ids[0]
	}
	st.cancelInput(s.ID)
	s.PendingSplit.Set(nil)
	s.Workspaces.Set(ws)
	s.Workspace.Set(n)
	s.Focus.Set(focus)
	s.Panes.Set(ids)
	s.Zoomed.Set("")
	s.Layout.Set(dst.Layout)
	s.Arrange.Set(nil)
}
