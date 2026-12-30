package session

import (
	"cmp"
	"errors"
	"maps"
	"slices"

	"github.com/Gaurav-Gosain/tuios/internal/layout"
)

// SplitPlacement says where a new window goes in the split tree.
type SplitPlacement struct {
	// Target is the id of the pane the split cuts in two.
	Target string
	// Side is the side of the target the new pane takes.
	Side layout.Side
	// Share is the new pane's share of the target's space, 0 for the
	// tree's default.
	Share float64
	// Place lays the workspace out in the daemon, for a session no client
	// shows.
	Place bool
}

var errSplitNotTiled = errors.New("the pane is not tiled, so it cannot be split. Split a tiled pane, or tile this one first")

type layoutEdit struct {
	state *SessionState
	box   layout.Rect
	trees map[int]*layout.BSPTree
	ids   map[string]int
	owner map[int]string
	next  int
}

func newLayoutEdit(state *SessionState, box layout.Rect) *layoutEdit {
	e := &layoutEdit{state: state, box: box, trees: map[int]*layout.BSPTree{}, ids: maps.Clone(state.WindowToBSPID), owner: map[int]string{}}
	if e.ids == nil {
		e.ids = map[string]int{}
	}
	e.next = max(state.NextBSPWindowID, 1)
	for id, n := range e.ids {
		e.owner[n] = id
		e.next = max(e.next, n+1)
	}
	return e
}

func (e *layoutEdit) leaf(id string) int {
	if n, ok := e.ids[id]; ok && e.owner[n] == id {
		return n
	}
	n := e.next
	e.next++
	e.ids[id], e.owner[n] = n, id
	return n
}

func tiledPane(w *WindowState) bool {
	return !w.Minimized && !w.IsFloating && !w.Popup && w.Rail == ""
}

func (e *layoutEdit) tree(ws int) *layout.BSPTree {
	if t := e.trees[ws]; t != nil {
		return t
	}
	t := layout.NewBSPTree()
	t.AutoScheme = layout.AutoScheme(e.state.TilingScheme)
	if wire := e.state.WorkspaceTrees[ws]; wire != nil && wire.Root != nil {
		t = (&layout.SerializedBSPTree{Root: toLayoutNode(wire.Root), AutoScheme: wire.AutoScheme, DefaultRatio: wire.DefaultRatio}).Deserialize()
	}
	on := map[string]bool{}
	for i := range e.state.Windows {
		if w := &e.state.Windows[i]; w.Workspace == ws && tiledPane(w) {
			on[w.ID] = true
		}
	}
	for _, n := range t.GetAllWindowIDs() {
		if !on[e.owner[n]] {
			t.RemoveWindow(n)
		}
	}
	for i := range e.state.Windows {
		w := &e.state.Windows[i]
		if !on[w.ID] || t.HasWindow(e.leaf(w.ID)) {
			continue
		}
		at := 0
		if ids := t.GetAllWindowIDs(); len(ids) > 0 {
			at = ids[len(ids)-1]
		}
		t.InsertWindow(e.leaf(w.ID), at, layout.SplitNone, 0, e.box, 0)
	}
	e.trees[ws] = t
	return t
}

func (e *layoutEdit) commit() {
	trees := maps.Clone(e.state.WorkspaceTrees)
	if trees == nil {
		trees = map[int]*SerializedBSPTree{}
	}
	for ws, t := range e.trees {
		if t.IsEmpty() {
			delete(trees, ws)
			continue
		}
		s := t.Serialize()
		trees[ws] = &SerializedBSPTree{Root: toSessionNode(s.Root), AutoScheme: s.AutoScheme, DefaultRatio: s.DefaultRatio}
	}
	e.state.WorkspaceTrees, e.state.WindowToBSPID, e.state.NextBSPWindowID = trees, e.ids, e.next
	e.state.AutoTiling = true
	if e.state.LayoutMode == "" {
		e.state.LayoutMode = "bsp"
	}
}

type paneSize struct {
	pty        string
	cols, rows int
}

func (s *SessionState) scrollingWorkspace(ws int) bool {
	return cmp.Or(s.WorkspaceLayoutModes[ws], s.LayoutMode) == ArrangeModeScroll
}

func tiledWorkspaceRows(st *SessionState, ws int) []WindowRow {
	var rows []WindowRow
	for i := range st.Windows {
		w := &st.Windows[i]
		if w.Workspace == ws && tiledPane(w) {
			rows = append(rows, WindowRow{ID: w.ID})
		}
	}
	return rows
}

func workspaceArrangement(st *SessionState, box layout.Rect, ws int) (ArrangeTree, int) {
	ti := ArrangeTree{WS: ws, Grid: box, Tree: st.WorkspaceTrees[ws], Leaves: make(map[int]string)}
	ti.LS.Mode = cmp.Or(st.WorkspaceLayoutModes[ws], st.LayoutMode)
	ti.LS.Tiling = st.AutoTiling
	ti.LS.Scroll.Columns = st.WorkspaceScrollColumns[ws]
	border := 2
	if g := st.PaneGeometry; g != nil {
		ti.LS.Gap = g.PaneGap
		ti.LS.Scroll.ColumnWidth = g.ScrollColumnWidth
		if g.SharedBorders {
			border = 0
			ti.LS.Gap = max(1, ti.LS.Gap)
		}
	}
	if ti.LS.Mode == ArrangeModeMaster {
		m := st.WorkspaceMasterLayout[ws]
		ti.LS.Master.Position, ti.LS.Master.Count, ti.LS.Master.NoGrid = m.Position, m.Count, m.NoGrid
		ti.LS.Master.Ratio = st.WorkspaceMasterRatio[ws]
		if ti.LS.Master.Ratio == 0 && ws == st.CurrentWorkspace {
			ti.LS.Master.Ratio = st.MasterRatio
		}
		ti.LS.Master.StackRatio = st.WorkspaceStackRatio[ws]
		ti.LS.Master.Splits = st.WorkspaceMasterSplits[ws]
	}
	return ti, border
}

func (e *layoutEdit) strip(ws int) (*layout.ScrollingLayout, []string) {
	st := e.state
	ti, _ := workspaceArrangement(st, e.box, ws)
	focus := st.WorkspaceFocus[ws]
	if ws == st.CurrentWorkspace {
		focus = st.FocusedWindowID
		if st.ScrollStrip != nil {
			ti.LS.Scroll.ViewportX = &st.ScrollStrip.ViewportX
		}
	}
	return ti.Strip(tiledWorkspaceRows(st, ws), focus)
}

func (e *layoutEdit) swap(ws int, a, b string) (int, error) {
	if !e.state.scrollingWorkspace(ws) {
		e.tree(ws).SwapWindows(e.leaf(a), e.leaf(b))
		return ws, nil
	}
	sl, ids := e.strip(ws)
	if !sl.SwapWindows(slices.Index(ids, a)+1, slices.Index(ids, b)+1) {
		return 0, errors.New("choose two tiled panes in the scrolling layout")
	}
	cols := maps.Clone(e.state.WorkspaceScrollColumns)
	if cols == nil {
		cols = make(map[int][]SerializedScrollColumn)
	}
	cols[ws] = ArrangeColumns(sl, ids)
	e.state.WorkspaceScrollColumns = cols
	if ws == e.state.CurrentWorkspace && (e.state.FocusedWindowID == a || e.state.FocusedWindowID == b) {
		sl.ScrollToFocusedColumn(e.box.W)
		e.state.ScrollStrip = &ScrollStripState{ViewportX: sl.ViewportX}
	}
	return ws, nil
}

func (e *layoutEdit) rectangles(ws int, tree *layout.BSPTree) map[int]layout.Rect {
	ti, _ := workspaceArrangement(e.state, e.box, ws)
	if ti.LS.Mode == ArrangeModeMaster && ti.LS.Tiling {
		rows := tiledWorkspaceRows(e.state, ws)
		rects := make(map[int]layout.Rect, len(rows))
		for id, r := range ti.Arrange(rows, "").Rects {
			rects[e.leaf(id)] = layout.Rect{X: r.X, Y: r.Y, W: r.W, H: r.H}
		}
		return rects
	}
	if !e.state.scrollingWorkspace(ws) {
		return tree.ApplyLayout(e.box, ti.LS.Gap)
	}
	sl, ids := e.strip(ws)
	sl.ClampViewport(e.box.W)
	rects := make(map[int]layout.Rect, len(ids))
	for n, r := range sl.ComputePositions(e.box.W, e.box.H, e.box.Y) {
		r.X += e.box.X
		rects[e.leaf(ids[n-1])] = r
	}
	return rects
}

func (e *layoutEdit) place() []paneSize {
	var sizes []paneSize
	border := 2
	if g := e.state.PaneGeometry; g != nil && g.SharedBorders {
		border = 0
	}
	for ws, t := range e.trees {
		rects := e.rectangles(ws, t)
		zoomed := ""
		for i := range e.state.Windows {
			if w := &e.state.Windows[i]; w.Workspace == ws && w.Zoomed {
				zoomed = w.ID
			}
		}
		for i := range e.state.Windows {
			w := &e.state.Windows[i]
			r, ok := rects[e.ids[w.ID]]
			if w.Workspace != ws || !ok {
				continue
			}
			if w.ID == zoomed {
				r = e.box
			}
			unplaced := w.Unplaced
			w.Unplaced = false
			if !unplaced && w.X == r.X && w.Y == r.Y && w.Width == r.W && w.Height == r.H {
				continue
			}
			w.X, w.Y, w.Width, w.Height = r.X, r.Y, r.W, r.H
			sizes = append(sizes, paneSize{w.PTYID, max(r.W-border, 1), max(r.H-border, 1)})
		}
	}
	return sizes
}

func (s *Session) layoutBox() layout.Rect {
	w, h := s.Size()
	if w <= 0 {
		w = 80
	}
	if h <= 0 {
		h = 24
	}
	r := s.LayoutReserve()
	return layout.Rect{X: r.Left, Y: r.Top, W: max(w-r.Left-r.Right, 2), H: max(h-r.Top-r.Bottom, 2)}
}

func (s *Session) arrangeLayout(place bool, edit func(state *SessionState, e *layoutEdit) (int, error)) error {
	box := s.layoutBox()
	var sizes []paneSize
	err := s.mutateState(func(state *SessionState) error {
		e := newLayoutEdit(state, box)
		ws, err := edit(state, e)
		if err != nil {
			return err
		}
		place = place && ws > 0 && (state.AutoTiling || len(e.trees) > 0)
		if place {
			e.tree(ws)
		}
		if len(e.trees) > 0 {
			e.commit()
			for ws := range e.trees {
				s.noteTreeOpLocked(state.Version+1, "", ws)
			}
		}
		if place {
			sizes = e.place()
		}
		state.DaemonLayout = state.Version + 1
		return nil
	})
	s.resizePanes(sizes)
	return err
}

func (s *Session) resizePanes(sizes []paneSize) {
	for _, z := range sizes {
		if pty := s.GetPTY(z.pty); pty != nil {
			_ = pty.Resize(z.cols, z.rows)
		}
	}
}

func toLayoutNode(n *SerializedBSPNode) *layout.SerializedNode {
	if n == nil {
		return nil
	}
	return &layout.SerializedNode{WindowID: n.WindowID, SplitType: n.SplitType, SplitRatio: n.SplitRatio, Left: toLayoutNode(n.Left), Right: toLayoutNode(n.Right)}
}

func toSessionNode(n *layout.SerializedNode) *SerializedBSPNode {
	if n == nil {
		return nil
	}
	return &SerializedBSPNode{WindowID: n.WindowID, SplitType: n.SplitType, SplitRatio: n.SplitRatio, Left: toSessionNode(n.Left), Right: toSessionNode(n.Right)}
}
