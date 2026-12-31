package store

import (
	"maps"
	"slices"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/layout"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	cells "github.com/Gaurav-Gosain/tuios/internal/layout"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const modeFloating = "floating"

// Floating tells whether a pane of a session floats: over a tiled layout, or
// as every pane does with tiling off.
func (st *Store) Floating(session, pane string) bool {
	s := st.sessions[session]
	return s != nil && pane != "" && (s.LayoutMode.Peek() == modeFloating || st.floats(s, pane))
}

// SnapPane puts a floating pane in a part of the pane area: "left", "right",
// "full", a corner such as "top-left", or "unsnap" for the middle. It reports
// whether the pane floats.
func (st *Store) SnapPane(session, pane, where string) bool {
	if !st.Floating(session, pane) {
		return false
	}
	if st.sessions[session].Zoomed.Peek() != pane {
		st.Arrange(proto.ArrangeParams{Session: session, Op: "snap", Pane: pane, Mode: where})
	}
	return true
}

// PlacePane puts a floating pane at r, in cells of the pane area. With at, the
// cell the pointer let go of it, the pane stays in reach and snaps at an edge
// of the area.
func (st *Store) PlacePane(session, pane string, r session.ArrangeRect, at *session.ArrangeRect) {
	st.Arrange(proto.ArrangeParams{Session: session, Op: "rect", Pane: pane, Rect: &r, At: at})
}

// NudgePane moves a floating pane by dx and dy cells and makes it dw and dh
// cells larger, inside the pane area. It reports whether the pane floats.
func (st *Store) NudgePane(session, pane string, dx, dy, dw, dh int) bool {
	if !st.Floating(session, pane) {
		return false
	}
	s := st.sessions[session]
	if s.Zoomed.Peek() == pane {
		return true
	}
	a := s.Arrange.Peek()
	if a == nil {
		return false
	}
	r, ok := a.Rects[pane]
	if !ok {
		return false
	}
	b := a.Box
	r.W = min(max(r.W+dw, config.DefaultWindowWidth), b.W)
	r.H = min(max(r.H+dh, config.DefaultWindowHeight), b.H)
	r.X = max(min(r.X+dx, b.X+b.W-r.W), b.X)
	r.Y = max(min(r.Y+dy, b.Y+b.H-r.H), b.Y)
	st.PlacePane(session, pane, r, nil)
	return true
}

// GrowPane makes a pane by cells wider, or taller when wide is false: a
// floating pane at its right or bottom edge, a column of the scrolling layout,
// and a tiled pane at the edge it shares with a neighbour. Less than 0 makes it
// smaller.
func (st *Store) GrowPane(session, pane string, wide bool, by int) {
	s := st.sessions[session]
	if s == nil || pane == "" || by == 0 {
		return
	}
	if st.Floating(session, pane) {
		if wide {
			st.NudgePane(session, pane, 0, 0, by, 0)
		} else {
			st.NudgePane(session, pane, 0, 0, 0, by)
		}
		return
	}
	switch s.LayoutMode.Peek() {
	case "scrolling":
		if a := s.Arrange.Peek(); a != nil && wide {
			if r, ok := a.Rects[pane]; ok {
				st.Arrange(proto.ArrangeParams{Session: session, Op: "scroll.size", Pane: pane, Delta: r.W + by})
			}
		}
	case "master-stack":
		st.growMaster(s, pane, wide, by)
	default:
		st.growTile(s, pane, wide, by)
	}
}

// GrowPaneTo makes a pane percent of the pane area wide, or tall when wide is
// false.
func (st *Store) GrowPaneTo(session, pane string, wide bool, percent int) {
	s := st.sessions[session]
	if s == nil {
		return
	}
	r, ok := st.cellRects(s)[pane]
	if !ok {
		return
	}
	w, h := st.area(s)
	if wide {
		st.GrowPane(session, pane, true, w*percent/100-r.W)
		return
	}
	st.GrowPane(session, pane, false, h*percent/100-r.H)
}

func (st *Store) area(s *Session) (w, h int) {
	if a := s.Arrange.Peek(); a != nil && a.Box.W > 0 && a.Box.H > 0 {
		return a.Box.W, a.Box.H
	}
	if cols, rows := st.GridOf(s); cols > 0 {
		return cols, rows
	}
	return 160, 45
}

func (st *Store) growMaster(s *Session, pane string, wide bool, by int) {
	a := s.Arrange.Peek()
	if a == nil || a.Master == nil || a.Master.Vertical != wide {
		return
	}
	r, ok := a.Rects[pane]
	if !ok {
		return
	}
	at, size, from := a.Master.At-a.Box.X, a.Box.W, r.X
	if !wide {
		at, size, from = a.Master.At-a.Box.Y, a.Box.H, r.Y
	}
	if from >= a.Master.At {
		by = -by
	}
	share := float64(at+by) / float64(max(size, 1))
	if !a.Master.Before {
		share = 1 - share
	}
	st.Arrange(proto.ArrangeParams{Session: s.ID, Op: "master.ratio", Ratio: layout.Ratio(share)})
}

func (st *Store) growTile(s *Session, pane string, wide bool, by int) {
	tree := s.Layout.Peek()
	split := edgeSplit(tree, pane, wide, true)
	if split == nil {
		if split = edgeSplit(tree, pane, wide, false); split == nil {
			return
		}
		by = -by
	}
	w, h := st.area(s)
	a, b := split.A.Panes(), split.B.Panes()
	if len(a) == 0 || len(b) == 0 {
		return
	}
	for _, sp := range layout.Compute(layout.Input{Tree: tree, Panes: s.Panes.Peek(), W: float32(w), H: float32(h)}).Splits {
		if sp.Row == wide && sp.A == a[0] && sp.B == b[0] && sp.Span > 0 {
			st.Arrange(proto.ArrangeParams{Session: s.ID, Op: "split.ratio", Pane: a[0], Target: b[0], Ratio: layout.Ratio(sp.Ratio + float64(by)/float64(sp.Span))})
			return
		}
	}
}

func edgeSplit(l *proto.Layout, pane string, row, first bool) *proto.Layout {
	if l == nil || l.Leaf() {
		return nil
	}
	inA := containsPane(l.A, pane)
	side := l.B
	if inA {
		side = l.A
	}
	if deeper := edgeSplit(side, pane, row, first); deeper != nil {
		return deeper
	}
	if l.Row == row && inA == first && containsPane(side, pane) {
		return l
	}
	return nil
}

func placed(a *proto.Arrange, pane string, p proto.ArrangeParams, floating bool) *proto.Arrange {
	if a == nil {
		return nil
	}
	if _, ok := a.Rects[pane]; !ok {
		return nil
	}
	box := cells.Rect{X: a.Box.X, Y: a.Box.Y, W: a.Box.W, H: a.Box.H}
	var r cells.Rect
	if p.Op == "snap" {
		q, ok := session.SnapNamed(p.Mode)
		if !ok {
			return nil
		}
		r = cells.SnapBounds(box, q)
	} else {
		if p.Rect == nil {
			return nil
		}
		r = session.DropRect(box, *p.Rect, p.At, floating)
	}
	next := *a
	next.Rects = maps.Clone(a.Rects)
	next.Rects[pane] = session.ArrangeRect{X: r.X, Y: r.Y, W: r.W, H: r.H}
	return &next
}

func raised(a *proto.Arrange, pane string) *proto.Arrange {
	if a == nil {
		return a
	}
	i := slices.Index(a.Float, pane)
	to := len(a.Float) - 1
	if low := len(a.Float) - a.Kept; i < low {
		to = low - 1
	}
	if i < 0 || i == to {
		return a
	}
	next := *a
	next.Float = slices.Insert(slices.Delete(slices.Clone(a.Float), i, i+1), to, pane)
	return &next
}
