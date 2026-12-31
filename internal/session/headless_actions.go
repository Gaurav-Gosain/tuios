package session

import (
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/layout"
)

func (d *Daemon) runHeadlessAction(sess *Session, name string, base NewWindowOptions, onExit func(ptyID string)) (map[string]any, error) {
	if out, ok, err := d.runPaneAction(sess, name, base, onExit); ok {
		return out, err
	}
	if n, ok := actionDigit(name, "select_window_"); ok {
		return nil, headlessSelectWindow(sess, n, base.focusAskedBy)
	}
	if n, ok := actionDigit(name, "send_to_workspace_"); ok {
		return nil, d.headlessSendToWorkspace(sess, n, false, base.focusAskedBy)
	}
	if n, ok := actionDigit(name, "move_and_follow_"); ok {
		return nil, d.headlessSendToWorkspace(sess, n, true, base.focusAskedBy)
	}
	if dir, ok := directionOf(name, "focus_", "terminal_focus_"); ok {
		return nil, d.headlessFocusSide(sess, dir)
	}
	if dir, ok := directionOf(name, "swap_"); ok {
		return nil, d.headlessSwapSide(sess, dir)
	}
	if dir, cells, ok := resizeStepOf(name); ok {
		return nil, d.headlessResizeStep(sess, dir, cells)
	}
	if op, mode, ok := layoutActionOp(name); ok {
		return nil, d.headlessArrange(sess, base.caller, op, mode)
	}
	if horizontal, pct, ok := paneShareOf(name); ok {
		return nil, d.headlessPaneShare(sess, horizontal, pct)
	}
	if horizontal, cells, ok := nearEdgeOf(name); ok {
		return nil, d.headlessNearEdge(sess, horizontal, cells)
	}
	if scheme, ok := tilingSchemeOf(name); ok {
		return d.headlessTilingScheme(sess, scheme)
	}
	switch name {
	case "resize_master_grow", "resize_master_shrink":
		side := layout.SideRight
		if name == "resize_master_shrink" {
			side = layout.SideLeft
		}
		return nil, d.headlessResizeStep(sess, side, 4)
	case "resize_height_grow", "resize_height_shrink":
		side := layout.SideDown
		if name == "resize_height_shrink" {
			side = layout.SideUp
		}
		return nil, d.headlessResizeStep(sess, side, 2)
	case "kill_session":
		if base.caller == nil {
			return nil, errNeedsClient{verb: "Action " + name}
		}
		if _, verr := d.callVerb(base.caller, "kill-session", map[string]any{"session": sess.Name()}); verr != nil {
			return nil, verr
		}
		return nil, nil
	case "last_pane":
		return nil, headlessLastPane(sess, base.focusAskedBy)
	case "break_pane":
		return d.headlessBreakPane(sess, base.focusAskedBy)
	case "close_workspace":
		return headlessCloseWorkspace(sess, base.closeAskedBy)
	case "move_workspace_left":
		return nil, headlessMoveWorkspace(sess, -1)
	case "move_workspace_right":
		return nil, headlessMoveWorkspace(sess, 1)
	case "minimize_window":
		return nil, sess.SetDaemonWindowMinimized("", true)
	case "restore_all":
		return nil, headlessRestoreAll(sess)
	}
	return nil, errNeedsClient{verb: "Action " + name}
}

func actionDigit(name, prefix string) (int, bool) {
	rest, ok := strings.CutPrefix(name, prefix)
	if !ok || len(rest) != 1 {
		return 0, false
	}
	n, err := strconv.Atoi(rest)
	return n, err == nil && n >= 1 && n <= 9
}

func headlessSelectWindow(sess *Session, n int, askedBy string) error {
	state := sess.GetState()
	count := 0
	for _, w := range state.Windows {
		if w.Workspace != state.CurrentWorkspace || state.AutoTiling && w.Minimized {
			continue
		}
		count++
		if count == n {
			return sess.focusDaemonWindowFor(w.ID, askedBy)
		}
	}
	return errfmt.Errorf("workspace %d has %d windows, so there is no window %d", state.CurrentWorkspace, count, n)
}

func headlessLastPane(sess *Session, askedBy string) error {
	state := sess.GetState()
	cur, _ := focusedWindowID(state)
	for _, id := range state.FocusHistory[state.CurrentWorkspace] {
		if id == cur {
			continue
		}
		if i, err := findWindowStateIndex(state.Windows, id); err == nil && state.Windows[i].Workspace == state.CurrentWorkspace {
			return sess.focusDaemonWindowFor(id, askedBy)
		}
	}
	return errfmt.Errorf("no pane to go back to on workspace %d", state.CurrentWorkspace)
}

func (d *Daemon) headlessSendToWorkspace(sess *Session, ws int, follow bool, askedBy string) error {
	state := sess.GetState()
	id, err := focusedWindowID(state)
	if err != nil {
		return err
	}
	from := state.CurrentWorkspace
	if err := sess.moveDaemonWindowToWorkspaceFor(id, ws, askedBy); err != nil {
		return err
	}
	if w, ok := findWindowState(state, id); ok && w.Workspace != ws && tiledPane(&w) {
		d.layoutAfterMove(sess, w.Workspace)
		d.layoutAfterMove(sess, ws)
	}
	if err := holdForTest("hold_send_away"); err != nil {
		return err
	}
	after := sess.GetState()
	if _, err := findWindowStateIndex(after.Windows, id); err != nil {
		return nil
	}
	if follow {
		return sess.followDaemonWindowFor(id, askedBy)
	}
	if after.FocusedWindowID != id {
		return nil
	}
	next := ""
	for _, h := range after.FocusHistory[from] {
		if j, err := findWindowStateIndex(after.Windows, h); err == nil && h != id && after.Windows[j].Workspace == from {
			next = h
			break
		}
	}
	if next == "" {
		for _, w := range after.Windows {
			if w.Workspace == from && w.ID != id {
				next = w.ID
				break
			}
		}
	}
	if next == "" {
		return nil
	}
	return sess.focusDaemonWindowFor(next, askedBy)
}

func (d *Daemon) headlessBreakPane(sess *Session, askedBy string) (map[string]any, error) {
	state := sess.GetState()
	id, err := focusedWindowID(state)
	if err != nil {
		return nil, err
	}
	used := map[int]bool{}
	for _, w := range state.Windows {
		used[w.Workspace] = true
	}
	ws := 0
	for n := 1; n <= state.workspaceBound(); n++ {
		if !used[n] && !IsScratchWorkspace(n) {
			ws = n
			break
		}
	}
	if ws == 0 {
		return nil, errfmt.Errorf("every workspace has a pane, so there is none to break the pane out to")
	}
	if err := d.headlessSendToWorkspace(sess, ws, true, askedBy); err != nil {
		return nil, err
	}
	return map[string]any{"window_id": id, "workspace": ws}, nil
}

func headlessCloseWorkspace(sess *Session, by string) (map[string]any, error) {
	state := sess.GetState()
	ws := state.CurrentWorkspace
	closed := []string{}
	for _, id := range WindowsToCloseOnWorkspace(state.Windows, ws) {
		if _, err := sess.CloseDaemonWindow(id, by); err != nil {
			if _, gone := findWindowStateIndex(sess.GetState().Windows, id); gone != nil {
				continue
			}
			return nil, err
		}
		closed = append(closed, id)
	}
	return map[string]any{"workspace": ws, "closed": closed}, nil
}

func headlessMoveWorkspace(sess *Session, delta int) error {
	state := sess.GetState()
	from := state.CurrentWorkspace
	to := from + delta
	if IsScratchWorkspace(from) || to < 1 || to > state.workspaceBound() {
		return nil
	}
	used := []int{}
	for _, w := range state.Windows {
		used = append(used, w.Workspace)
	}
	if !slices.Contains(used, to) {
		return nil
	}
	order := []int{to, from}
	if delta < 0 {
		order = []int{from, to}
	}
	_, err := sess.RenumberWorkspaces(order)
	return err
}

func headlessRestoreAll(sess *Session) error {
	state := sess.GetState()
	for _, w := range state.Windows {
		if w.Workspace == state.CurrentWorkspace && w.Minimized {
			if err := sess.SetDaemonWindowMinimized(w.ID, false); err != nil {
				return err
			}
		}
	}
	return nil
}

func directionOf(name string, prefixes ...string) (layout.Side, bool) {
	for _, pre := range prefixes {
		if rest, ok := strings.CutPrefix(name, pre); ok {
			return layout.ParseSide(rest)
		}
	}
	return 0, false
}

func resizeStepOf(name string) (layout.Side, int, bool) {
	rest, ok := strings.CutPrefix(name, "resize_pane_")
	if !ok {
		return 0, 0, false
	}
	dir, n, ok := strings.Cut(rest, "_")
	if !ok {
		return 0, 0, false
	}
	side, ok := layout.ParseSide(dir)
	cells, err := strconv.Atoi(n)
	if !ok || err != nil || cells <= 0 {
		return 0, 0, false
	}
	return side, cells, true
}

func (d *Daemon) neighbourOf(sess *Session, side layout.Side) (*WindowState, *WindowState, error) {
	state := sess.GetState()
	id, err := focusedWindowID(state)
	if err != nil {
		return nil, nil, err
	}
	i, err := findWindowStateIndex(state.Windows, id)
	if err != nil {
		return nil, nil, err
	}
	from := &state.Windows[i]
	if from.Workspace != state.CurrentWorkspace || from.Minimized {
		return nil, nil, errfmt.Errorf("the focused pane is not shown on the current workspace")
	}
	rects := map[string]layout.Rect{}
	tiled := state.AutoTiling && tiledPane(from) && d.daemonArranges(sess, from.Workspace)
	if tiled {
		box := sess.layoutBox()
		e := newLayoutEdit(state, box)
		byLeaf := e.rectangles(from.Workspace, e.tree(from.Workspace))
		for wid, leaf := range e.ids {
			if r, ok := byLeaf[leaf]; ok {
				rects[wid] = r
			}
		}
	}
	var cands []layout.Rect
	var wins []*WindowState
	for j := range state.Windows {
		w := &state.Windows[j]
		if w.ID == from.ID || w.Workspace != from.Workspace || w.Minimized {
			continue
		}
		r := layout.Rect{X: w.X, Y: w.Y, W: w.Width, H: w.Height}
		if tiled {
			var ok bool
			if r, ok = rects[w.ID]; !ok {
				continue
			}
		}
		cands, wins = append(cands, r), append(wins, w)
	}
	origin := layout.Rect{X: from.X, Y: from.Y, W: from.Width, H: from.Height}
	if tiled {
		origin = rects[from.ID]
	}
	n := layout.Neighbour(origin, cands, side, !tiled)
	if n < 0 {
		return from, nil, errfmt.Errorf("no pane %s of the focused one", sideName(side))
	}
	return from, wins[n], nil
}

func sideName(s layout.Side) string {
	return [...]string{"left", "right", "up", "down"}[s]
}

func (d *Daemon) headlessFocusSide(sess *Session, side layout.Side) error {
	_, to, err := d.neighbourOf(sess, side)
	if err != nil {
		return err
	}
	return sess.FocusDaemonWindow(to.ID)
}

func (d *Daemon) headlessSwapSide(sess *Session, side layout.Side) error {
	from, to, err := d.neighbourOf(sess, side)
	if err != nil {
		return err
	}
	if !d.daemonArranges(sess, from.Workspace) || !sess.GetState().AutoTiling || !tiledPane(from) || !tiledPane(to) || from.Workspace != to.Workspace {
		if verr := d.swapPanes(sess, from, to); verr != nil {
			return errors.New(verr.Message)
		}
		return nil
	}
	return sess.arrangeLayout(!d.hasTUIClient(sess), func(_ *SessionState, e *layoutEdit) (int, error) {
		return e.swap(from.Workspace, from.ID, to.ID)
	})
}

func (d *Daemon) headlessResizeStep(sess *Session, side layout.Side, cells int) error {
	horizontal := side == layout.SideLeft || side == layout.SideRight
	if side == layout.SideLeft || side == layout.SideUp {
		cells = -cells
	}
	return d.editFocusedTile(sess, func(t *layout.BSPTree, leaf int, box layout.Rect) bool {
		return t.GrowPane(leaf, horizontal, float64(cells)/float64(max(extentOf(box, horizontal), 1)))
	})
}

func (d *Daemon) headlessPaneShare(sess *Session, horizontal bool, pct int) error {
	return d.editFocusedTile(sess, func(t *layout.BSPTree, leaf int, box layout.Rect) bool {
		extent := max(extentOf(box, horizontal), 1)
		cur := t.ApplyLayout(box, 0)[leaf]
		size := cur.H
		if horizontal {
			size = cur.W
		}
		return t.GrowPane(leaf, horizontal, float64(extent*pct/100-size)/float64(extent))
	})
}

func (d *Daemon) headlessNearEdge(sess *Session, horizontal bool, cells int) error {
	return d.editFocusedTile(sess, func(t *layout.BSPTree, leaf int, box layout.Rect) bool {
		return t.MoveNearBorder(leaf, horizontal, float64(cells)/float64(max(extentOf(box, horizontal), 1)))
	})
}

func extentOf(box layout.Rect, horizontal bool) int {
	if horizontal {
		return box.W
	}
	return box.H
}

func (d *Daemon) editFocusedTile(sess *Session, change func(t *layout.BSPTree, leaf int, box layout.Rect) bool) error {
	state := sess.GetState()
	id, err := focusedWindowID(state)
	if err != nil {
		return err
	}
	i, err := findWindowStateIndex(state.Windows, id)
	if err != nil {
		return err
	}
	w := state.Windows[i]
	if !state.AutoTiling || !tiledPane(&w) {
		return errfmt.Errorf("the focused pane is not tiled, so there is no layout to resize it in")
	}
	box := sess.layoutBox()
	err = sess.arrangeLayout(!d.hasTUIClient(sess), func(_ *SessionState, e *layoutEdit) (int, error) {
		if !change(e.tree(w.Workspace), e.leaf(w.ID), box) {
			return 0, errLayoutUnchanged
		}
		return w.Workspace, nil
	})
	if errors.Is(err, errLayoutUnchanged) {
		return nil
	}
	return err
}

func (d *Daemon) headlessTilingScheme(sess *Session, want tilingSchemeChoice) (map[string]any, error) {
	state := sess.GetState()
	if !state.AutoTiling {
		return nil, actionRefused("tiling is off, so there is no tiling scheme to set. Turn tiling on first")
	}
	ws := state.CurrentWorkspace
	var scheme layout.AutoScheme
	err := sess.arrangeLayout(!d.hasTUIClient(sess), func(_ *SessionState, e *layoutEdit) (int, error) {
		t := e.tree(ws)
		if t.IsEmpty() {
			return 0, actionRefused("workspace %d has no tiled pane, so it has no tree to set the scheme of", ws)
		}
		scheme = want.scheme
		if want.next {
			scheme = t.AutoScheme.Next()
		}
		if t.AutoScheme == scheme {
			return 0, errLayoutUnchanged
		}
		t.AutoScheme = scheme
		return ws, nil
	})
	if err != nil && !errors.Is(err, errLayoutUnchanged) {
		return nil, err
	}
	return map[string]any{"workspace": ws, "tiling_scheme": scheme.String()}, nil
}
