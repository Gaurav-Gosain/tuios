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
	cur := func() *store.Session { return st.Session(st.Selected.Peek()) }
	with := func(fn func(s *store.Session, focus string)) func(Action) {
		return func(Action) {
			if s := cur(); s != nil {
				fn(s, s.Focus.Peek())
			}
		}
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
	cycle := func(d int) func(Action) {
		return with(func(s *store.Session, f string) {
			ids := s.Panes.Peek()
			if len(ids) < 2 {
				return
			}
			i := max(slices.Index(ids, f), 0)
			st.FocusPane(s.ID, ids[(i+d+len(ids))%len(ids)])
		})
	}
	r.Handle(cycle(1), "next_window", "prefix_next_window", "window_prefix_next", "terminal_next_window")
	r.Handle(cycle(-1), "prev_window", "prefix_prev_window", "window_prefix_prev", "terminal_prev_window")
	for n := range 10 {
		r.Handle(with(func(s *store.Session, _ string) {
			ids, i := s.Panes.Peek(), n-1
			if n == 0 {
				i = 9
			}
			if i < len(ids) {
				st.FocusPane(s.ID, ids[i])
			}
		}), "prefix_select_"+strconv.Itoa(n))
	}
	for _, dir := range []string{"left", "right", "up", "down"} {
		r.Handle(with(func(s *store.Session, f string) {
			if s.Zoomed.Peek() != "" {
				return
			}
			if l := s.Layout.Peek(); l != nil {
				if n := l.Neighbor(f, dir); n != "" {
					st.FocusPane(s.ID, n)
				}
			}
		}), "terminal_focus_"+dir)
	}
	r.Handle(with(func(s *store.Session, f string) {
		if f != "" && len(s.Panes.Peek()) > 1 {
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
		return with(func(s *store.Session, _ string) {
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
	r.Handle(with(func(s *store.Session, _ string) {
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
			st.Arrange(proto.ArrangeParams{Session: s.ID, Op: op, Pane: f})
		}), name)
	}
	for n := 1; n <= 9; n++ {
		r.Handle(with(func(s *store.Session, f string) {
			st.Arrange(proto.ArrangeParams{Session: s.ID, Op: "restore", Pane: f, Delta: n})
		}), "minimize_prefix_restore_"+strconv.Itoa(n))
	}
	for i, corner := range []string{"top-left", "top-right", "bottom-left", "bottom-right"} {
		r.Handle(with(func(s *store.Session, f string) {
			if s.LayoutMode.Peek() == "floating" {
				st.Arrange(proto.ArrangeParams{Session: s.ID, Op: "snap", Pane: f, Mode: corner})
			}
		}), "snap_corner_"+strconv.Itoa(i+1))
	}
	for _, side := range []string{"left", "right"} {
		r.Handle(with(func(s *store.Session, f string) {
			if s.LayoutMode.Peek() == "floating" {
				st.Arrange(proto.ArrangeParams{Session: s.ID, Op: "snap", Pane: f, Mode: side})
				return
			}
			if l := s.Layout.Peek(); l != nil {
				if n := l.Neighbor(f, side); n != "" {
					st.FocusPane(s.ID, n)
				}
			}
		}), "snap_"+side)
	}
	r.Handle(with(func(s *store.Session, f string) {
		st.Arrange(proto.ArrangeParams{Session: s.ID, Op: "snap", Pane: f, Mode: "full"})
	}), "snap_fullscreen")
	r.Handle(with(func(s *store.Session, f string) {
		st.Arrange(proto.ArrangeParams{Session: s.ID, Op: "snap", Pane: f, Mode: "unsnap"})
	}), "unsnap")
}
