package session

import (
	"cmp"

	"github.com/Gaurav-Gosain/tuios/internal/layout"
)

// Choose and add under one lock so simultaneous launches see the preceding pane.
// An explicit workspace is the caller's choice, even if it is crowded.
func (d *Daemon) addAgentWindow(cs *connState, sess *Session, opts NewWindowOptions, onExit func(string)) (WindowState, *verbError, error) {
	sess.agentPlacementMu.Lock()
	defer sess.agentPlacementMu.Unlock()
	if opts.Workspace == 0 {
		st := sess.GetState()
		first := cmp.Or(d.callerWorkspaceIn(cs, sess), st.CurrentWorkspace, 1)
		opts.Workspace = agentWorkspace(st, sess.layoutBox(), first, opts.id)
		if opts.Workspace != first {
			opts.Focus = false
		}
	}
	return d.addWindowFor(cs, "start-agent", sess, opts, onExit)
}

func agentWorkspace(st *SessionState, box layout.Rect, first int, id string) int {
	n := st.workspaceBound()
	for i := range n {
		ws := 1 + (first-1+i)%n
		if agentFits(st, box, ws, id) {
			return ws
		}
	}
	return first
}

// Preview the same placement the client uses, including panes it has not laid
// out yet. The size limit applies to the PTY inside the border.
func agentFits(st *SessionState, box layout.Rect, ws int, id string) bool {
	var rows []WindowRow
	for i := range st.Windows {
		w := &st.Windows[i]
		if w.Workspace == ws && tiledPane(w) {
			rows = append(rows, WindowRow{ID: w.ID})
		}
	}
	if len(rows) == 0 {
		return true
	}
	rows = append(rows, WindowRow{ID: id})
	ti := ArrangeTree{WS: ws, Grid: box, Tree: st.WorkspaceTrees[ws], Leaves: make(map[int]string)}
	ti.LS.Mode = cmp.Or(st.WorkspaceLayoutModes[ws], st.LayoutMode)
	ti.LS.Tiling = st.AutoTiling
	border := 2
	if g := st.PaneGeometry; g != nil {
		ti.LS.Gap = g.PaneGap
		ti.LS.Scroll.ColumnWidth = g.ScrollColumnWidth
		if g.SharedBorders {
			border = 0
			ti.LS.Gap = max(1, ti.LS.Gap)
		}
	}
	fits := func(w, h int) bool { return w-border >= 40 && h-border >= 10 }
	switch ti.Mode() {
	case ArrangeModeFloating:
		return true
	case ArrangeModeBSP:
		for key, num := range st.WindowToBSPID {
			ti.Leaves[num] = key
		}
		focus := st.WorkspaceFocus[ws]
		if ws == st.CurrentWorkspace && st.FocusedWindowID != "" {
			focus = st.FocusedWindowID
		}
		tree, _, _, _ := PlaceMissing(ti, rows, focus, PlaceContext{})
		for _, r := range tree.ApplyLayout(box, ti.LS.Gap) {
			if !fits(r.W, r.H) {
				return false
			}
		}
		return true
	case ArrangeModeMaster:
		m := st.WorkspaceMasterLayout[ws]
		ti.LS.Master.Position, ti.LS.Master.Count, ti.LS.Master.NoGrid = m.Position, m.Count, m.NoGrid
		ti.LS.Master.Ratio = st.WorkspaceMasterRatio[ws]
		if ti.LS.Master.Ratio == 0 && ws == st.CurrentWorkspace {
			ti.LS.Master.Ratio = st.MasterRatio
		}
		ti.LS.Master.StackRatio = st.WorkspaceStackRatio[ws]
		ti.LS.Master.Splits = st.WorkspaceMasterSplits[ws]
	case ArrangeModeScroll:
		ti.LS.Scroll.Columns = st.WorkspaceScrollColumns[ws]
	}
	r := ti.Arrange(rows, id).Rects[id]
	return fits(r.W, r.H)
}
