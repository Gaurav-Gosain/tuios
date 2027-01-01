package keys

import (
	"slices"
	"strconv"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

var arrangeOps = map[string]string{
	"prefix_toggle_tiling": "tiling", "toggle_tiling": "tiling", "window_prefix_tiling": "tiling",
	"cycle_layout":        "next",
	"prefix_rotate_split": "rotate", "rotate_split": "rotate",
	"prefix_equalize_splits": "equalize", "equalize_splits": "equalize",
	"window_prefix_float":   "float",
	"cycle_master_position": "master.position", "add_master": "master.add", "remove_master": "master.remove",
	"swap_with_master":   "master.swap",
	"scroll_cycle_width": "scroll.width", "scroll_maximize": "scroll.max",
	"scroll_consume": "scroll.consume", "scroll_expel": "scroll.expel",
	"scroll_move_left": "scroll.moveLeft", "scroll_move_right": "scroll.moveRight",
	"scroll_focus_left": "scroll.left", "scroll_focus_right": "scroll.right",
	"minimize_prefix_focused": "minimize", "minimize_window": "minimize",
	"minimize_prefix_restore_all": "restore", "restore_all": "restore",
}

// StoreActions has the router run the pane, layout, workspace and session
// actions through the store.
func StoreActions(r *Router, st *store.Store) {
	on := func(cur func() *store.Session, fn func(s *store.Session, focus string)) func(Action) {
		return func(Action) {
			if s := cur(); s != nil {
				fn(s, s.Focus.Peek())
			}
		}
	}
	with := func(fn func(s *store.Session, focus string)) func(Action) { return on(st.Active, fn) }
	under := func(fn func(s *store.Session, focus string)) func(Action) {
		return on(func() *store.Session { return st.Session(st.Selected.Peek()) }, fn)
	}
	split := func(dir string) func(Action) {
		return with(func(s *store.Session, f string) { st.Split(s.ID, f, dir) })
	}
	r.Handle(split(""), "new_window", "prefix_new_window", "window_prefix_new")
	r.Handle(split("down"), "split_horizontal", "prefix_split_horizontal")
	r.Handle(split("right"), "split_vertical", "prefix_split_vertical")
	r.Handle(with(func(s *store.Session, f string) {
		if f != "" {
			st.ClosePane(f)
		}
	}), "close_window", "prefix_close_window", "window_prefix_close")
	cycle := func(d int, move func(string, int)) func(Action) {
		return with(func(s *store.Session, _ string) { move(s.ID, d) })
	}
	r.Handle(cycle(1, st.CyclePane), "next_window", "prefix_next_window", "window_prefix_next")
	r.Handle(cycle(-1, st.CyclePane), "prev_window", "prefix_prev_window", "window_prefix_prev")
	r.Handle(cycle(1, st.CycleColumn), "terminal_next_window")
	r.Handle(cycle(-1, st.CycleColumn), "terminal_prev_window")
	for n := range 10 {
		r.Handle(with(func(s *store.Session, _ string) {
			ids, i := s.Panes.Peek(), n-1
			if n == 0 {
				i = 9
			}
			if i < len(ids) {
				st.ShowPane(s.ID, ids[i])
			}
		}), "prefix_select_"+strconv.Itoa(n))
	}
	for _, dir := range []string{"left", "right", "up", "down"} {
		r.Handle(with(func(s *store.Session, _ string) { st.FocusDirection(s.ID, dir) }), "terminal_focus_"+dir)
	}
	r.Handle(with(func(s *store.Session, f string) {
		if f != "" {
			st.Zoom(s.ID, f)
		}
	}), "prefix_fullscreen", "toggle_zoom")
	for n := 1; n <= 9; n++ {
		r.Handle(with(func(s *store.Session, _ string) { st.ShowWorkspace(s.ID, n) }),
			"workspace_prefix_switch_"+strconv.Itoa(n), "switch_workspace_"+strconv.Itoa(n))
		r.Handle(with(func(s *store.Session, f string) {
			if f != "" && n != s.Workspace.Peek() {
				st.MovePane(s.ID, f, n)
			}
		}), "workspace_prefix_move_"+strconv.Itoa(n))
	}
	step := func(d int) func(Action) {
		return under(func(s *store.Session, _ string) {
			ws := s.Workspaces.Peek()
			i := slices.IndexFunc(ws, func(w proto.Workspace) bool { return w.N == s.Workspace.Peek() })
			if i < 0 || len(ws) < 2 {
				return
			}
			st.ShowWorkspace(s.ID, ws[(i+d+len(ws))%len(ws)].N)
		})
	}
	r.Handle(step(1), "next_workspace")
	r.Handle(step(-1), "prev_workspace")
	r.Handle(under(func(s *store.Session, _ string) {
		for n := 1; n <= 9; n++ {
			used := slices.ContainsFunc(s.Workspaces.Peek(), func(w proto.Workspace) bool { return w.N == n && w.Panes > 0 })
			if !used && n != s.Workspace.Peek() {
				st.ShowWorkspace(s.ID, n)
				return
			}
		}
	}), "new_workspace")
	session := func(d int) func(Action) {
		return func(Action) {
			ids := st.Sessions.Peek()
			if len(ids) < 2 {
				return
			}
			i := max(slices.Index(ids, st.Selected.Peek()), 0)
			st.Select(ids[(i+d+len(ids))%len(ids)])
		}
	}
	r.Handle(session(1), "next_session")
	r.Handle(session(-1), "prev_session")
	for name, op := range arrangeOps {
		r.Handle(with(func(s *store.Session, f string) {
			if op == "restore" {
				f = ""
			}
			st.Arrange(proto.ArrangeParams{Session: s.ID, Op: op, Pane: f})
		}), name)
	}
	for n := 1; n <= 9; n++ {
		r.Handle(with(func(s *store.Session, _ string) {
			st.Arrange(proto.ArrangeParams{Session: s.ID, Op: "restore", Delta: n})
		}), "minimize_prefix_restore_"+strconv.Itoa(n))
	}
	snap := func(what, where string) func(Action) {
		return with(func(s *store.Session, f string) {
			if !st.SnapPane(s.ID, f, where) && st.Notify != nil {
				st.Notify(what + " needs tiling off or a floating pane.")
			}
		})
	}
	for i, corner := range []string{"top-left", "top-right", "bottom-left", "bottom-right"} {
		r.Handle(snap("Corner snapping", corner), "snap_corner_"+strconv.Itoa(i+1))
	}
	for _, side := range []string{"left", "right"} {
		r.Handle(with(func(s *store.Session, f string) {
			if !st.SnapPane(s.ID, f, side) {
				st.FocusDirection(s.ID, side)
			}
		}), "snap_"+side)
	}
	r.Handle(snap("Fullscreen", "full"), "snap_fullscreen")
	r.Handle(snap("Unsnap", "unsnap"), "unsnap")
	for name, d := range map[string][2]int{"left": {-2, 0}, "right": {2, 0}, "up": {0, -1}, "down": {0, 1}} {
		r.Handle(with(func(s *store.Session, f string) {
			if !st.NudgePane(s.ID, f, d[0], d[1], 0, 0) && st.Notify != nil {
				st.Notify("Float the window to move it with the keys.")
			}
		}), "nudge_window_"+name)
	}
	grow := func(wide bool, by int) func(Action) {
		return with(func(s *store.Session, f string) { st.GrowPane(s.ID, f, wide, by) })
	}
	r.Handle(grow(true, 4), "resize_master_grow")
	r.Handle(grow(true, -4), "resize_master_shrink")
	r.Handle(grow(false, 2), "resize_height_grow")
	r.Handle(grow(false, -2), "resize_height_shrink")
	for _, step := range []int{5, 20} {
		n := strconv.Itoa(step)
		r.Handle(grow(true, step), "resize_pane_right_"+n)
		r.Handle(grow(true, -step), "resize_pane_left_"+n)
		r.Handle(grow(false, step), "resize_pane_down_"+n)
		r.Handle(grow(false, -step), "resize_pane_up_"+n)
	}
	for percent := 50; percent <= 90; percent += 10 {
		n := strconv.Itoa(percent)
		r.Handle(with(func(s *store.Session, f string) { st.GrowPaneTo(s.ID, f, true, percent) }), "resize_width_"+n)
		r.Handle(with(func(s *store.Session, f string) { st.GrowPaneTo(s.ID, f, false, percent) }), "resize_height_"+n)
	}
}
