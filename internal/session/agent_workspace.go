package session

import (
	"cmp"

	"github.com/Gaurav-Gosain/tuios/internal/layout"
)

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

func agentFits(st *SessionState, box layout.Rect, ws int, id string) bool {
	rows := tiledWorkspaceRows(st, ws)
	if len(rows) == 0 {
		return true
	}
	rows = append(rows, WindowRow{ID: id})
	ti, border := workspaceArrangement(st, box, ws)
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
	}
	r := ti.Arrange(rows, id).Rects[id]
	return fits(r.W, r.H)
}
