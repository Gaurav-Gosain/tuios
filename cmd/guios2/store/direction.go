package store

import (
	"math"
	"slices"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/layout"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	cells "github.com/Gaurav-Gosain/tuios/internal/layout"
)

// FocusDirection moves the focus to the pane on one side of the focused one,
// picked by the rule of the terminal. The scrolling layout walks the columns.
func (st *Store) FocusDirection(session, dir string) {
	s := st.sessions[session]
	if s == nil {
		return
	}
	if s.LayoutMode.Peek() == "scrolling" && (dir == "left" || dir == "right") && !st.floats(s, s.Focus.Peek()) {
		st.Arrange(proto.ArrangeParams{Session: session, Op: "scroll." + dir, Pane: s.Focus.Peek()})
		return
	}
	if n := st.neighbour(s, dir, true); n != "" {
		st.ShowPane(session, n)
	}
}

// SwapDirection swaps the focused pane with the tiled pane on one side of it.
func (st *Store) SwapDirection(session, dir string) {
	s := st.sessions[session]
	if s == nil || s.LayoutMode.Peek() == "floating" || st.floats(s, s.Focus.Peek()) {
		return
	}
	if n := st.neighbour(s, dir, false); n != "" {
		st.SwapPanes(session, s.Focus.Peek(), n)
	}
}

// CyclePane moves the focus by d panes in the order of the session.
func (st *Store) CyclePane(session string, d int) {
	s := st.sessions[session]
	if s == nil {
		return
	}
	ids := s.Panes.Peek()
	if len(ids) < 2 {
		return
	}
	i := max(slices.Index(ids, s.Focus.Peek()), 0)
	st.ShowPane(session, ids[(i+d+len(ids))%len(ids)])
}

// CycleColumn moves the focus to the next or the previous column of the
// scrolling layout. The other layouts go through the panes.
func (st *Store) CycleColumn(session string, d int) {
	s := st.sessions[session]
	if s != nil && s.LayoutMode.Peek() == "scrolling" {
		st.FocusDirection(session, map[bool]string{true: "right", false: "left"}[d > 0])
		return
	}
	st.CyclePane(session, d)
}

func (st *Store) floats(s *Session, pane string) bool {
	a := s.Arrange.Peek()
	return a != nil && slices.Contains(a.Float, pane)
}

func (st *Store) neighbour(s *Session, dir string, floats bool) string {
	side, ok := cells.ParseSide(dir)
	if !ok {
		return ""
	}
	rects := st.cellRects(s)
	from, ok := rects[s.Focus.Peek()]
	if !ok {
		return ""
	}
	var ids []string
	var cands []cells.Rect
	for _, id := range s.Panes.Peek() {
		r, ok := rects[id]
		if !ok || id == s.Focus.Peek() || !floats && st.floats(s, id) {
			continue
		}
		ids, cands = append(ids, id), append(cands, r)
	}
	mode := s.LayoutMode.Peek()
	n := cells.Neighbour(from, cands, side, mode == "floating")
	if n < 0 && floats && st.Rules != nil && st.Rules.FocusWrap && mode != "floating" {
		n = cells.Wrap(from, cands, side)
	}
	if n < 0 {
		return ""
	}
	return ids[n]
}

func (st *Store) cellRects(s *Session) map[string]cells.Rect {
	a := s.Arrange.Peek()
	w, h := float32(160), float32(45)
	if cols, rows := st.GridOf(s); cols > 0 {
		w, h = float32(cols), float32(rows)
	}
	x, y := 0, 0
	if a != nil && a.Box.W > 0 && a.Box.H > 0 {
		x, y, w, h = a.Box.X, a.Box.Y, float32(a.Box.W), float32(a.Box.H)
	}
	out := map[string]cells.Rect{}
	for id, r := range layout.Compute(layout.Input{Tree: s.Layout.Peek(), Panes: s.Panes.Peek(), W: w, H: h}).Rects {
		left, top := math.Round(float64(r.X)), math.Round(float64(r.Y))
		out[id] = cells.Rect{X: x + int(left), Y: y + int(top), W: int(math.Round(float64(r.X+r.W)) - left), H: int(math.Round(float64(r.Y+r.H)) - top)}
	}
	if a != nil {
		for id, r := range a.Rects {
			out[id] = cells.Rect{X: r.X, Y: r.Y, W: r.W, H: r.H}
		}
	}
	return out
}
