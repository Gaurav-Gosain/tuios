// Package layout places the panes of a session on the stage. It is plain Go:
// it reads the daemon's split tree or arrangement and the stage size, and
// returns a rectangle per pane, the split bars a drag moves and the order
// panes stack in. The shell reads it through one memo per session.
package layout

import (
	"cmp"
	"maps"
	"slices"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	cells "github.com/Gaurav-Gosain/tuios/internal/layout"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

// Rect is a rectangle in DIPs.
type Rect struct{ X, Y, W, H float32 }

// Input is what a layout depends on.
type Input struct {
	// Tree is the split tree of a bsp workspace, nil for one pane alone.
	Tree *proto.Layout
	// Panes are the panes the workspace shows, in the daemon's order.
	Panes []string
	// Focus is the pane the user was in last; Zoomed the pane that fills
	// the stage, or "".
	Focus, Zoomed string
	// Arrange places the panes of every layout but bsp, and the panes
	// that float over any layout. Nil for a bsp workspace with no float.
	Arrange *proto.Arrange
	// W and H are the stage size. Gap is the room between two panes and
	// Outer the room between the panes and the stage edge.
	W, H, Gap, Outer float32
	// Cols and Rows are the stage in cells, 0 when nothing says. They place
	// the panes that float while the Box of Arrange is still the one from
	// before the window changed its size.
	Cols, Rows int
}

// Split is a bar between the two sides of a split, which a drag moves.
type Split struct {
	// Path names the split in the tree: "" for the root, then "a" or "b"
	// for each step down.
	Path string
	// Row tells a split of side by side panes, so the bar is upright.
	Row bool
	// Ratio is the share of the first side, Span the size in DIPs that
	// a ratio of 1 takes: a drag of d DIPs adds d/Span.
	Ratio float64
	Span  float32
	// A and B are the first panes of each side, which the daemon's
	// split.ratio op names the split by.
	A, B string
	Bar  Rect
}

// Master is the bar between the masters and the stack of a master-stack
// layout.
type Master struct {
	Vertical, Before bool
	// Share is the masters' share of the box, Span the size in DIPs of
	// the box along the drag.
	Share float64
	Span  float32
	Bar   Rect
}

// Result is a laid out workspace.
type Result struct {
	// Rects holds a rectangle for each pane shown. A pane of the
	// workspace with no rectangle is hidden, as under a zoomed pane.
	Rects map[string]Rect
	// Order is the paint order: tiled panes first, floating panes after
	// in the daemon's order, top last.
	Order []string
	// Floats is how many panes at the end of Order float.
	Floats int
	// Strip is the strip of the scrolling layout. The rectangles of its
	// panes are then where they are on the strip, which the shell scrolls.
	// Nil in the other layouts and under a zoomed pane.
	Strip           *Strip
	Splits          []Split
	Master          *Master
	Preview         Rect
	First, PageSize int
}

// Strip is the strip of the scrolling layout in DIPs: where it is scrolled
// to, how wide its columns are together, and how much of it shows.
type Strip struct {
	Offset, Width, View float32
	// Cell is the width of a cell and Cells the offset in cells, which the
	// daemon counts in.
	Cell  float32
	Cells int
}

// End is the farthest the strip scrolls.
func (s Strip) End() float32 { return max(s.Width-s.View, 0) }

// Column is a column of the strip: its panes from top to bottom.
type Column struct {
	Panes []string
	X, W  float32
}

// Columns returns the columns of a scrolling layout from left to right.
func (r Result) Columns() []Column {
	if r.Strip == nil {
		return nil
	}
	var out []Column
	for _, id := range r.Order[:len(r.Order)-r.Floats] {
		b := r.Rects[id]
		i := slices.IndexFunc(out, func(c Column) bool { return c.X == b.X })
		if i < 0 {
			out = append(out, Column{X: b.X, W: b.W})
			i = len(out) - 1
		}
		out[i].Panes = append(out[i].Panes, id)
	}
	slices.SortFunc(out, func(a, b Column) int { return cmp.Compare(a.X, b.X) })
	for _, c := range out {
		slices.SortFunc(c.Panes, func(a, b string) int { return cmp.Compare(r.Rects[a].Y, r.Rects[b].Y) })
	}
	return out
}

// Widen returns r with the column of pane w DIPs wide and the columns after
// it moved along, as while a drag of its edge runs.
func (r Result) Widen(pane string, w float32) Result {
	b, ok := r.Rects[pane]
	if r.Strip == nil || !ok {
		return r
	}
	d, strip := w-b.W, *r.Strip
	strip.Width += d
	r.Strip, r.Rects = &strip, maps.Clone(r.Rects)
	for _, id := range r.Order[:len(r.Order)-r.Floats] {
		o := r.Rects[id]
		switch {
		case o.X == b.X:
			o.W = w
		case o.X > b.X:
			o.X += d
		}
		r.Rects[id] = o
	}
	return r
}

// Hold returns r with pane at box, as while a drag moves or sizes it.
func (r Result) Hold(pane string, box Rect) Result {
	if _, ok := r.Rects[pane]; !ok {
		return r
	}
	r.Rects = maps.Clone(r.Rects)
	r.Rects[pane] = box
	return r
}

// Equal tells whether two results place every pane and bar alike.
func (r Result) Equal(o Result) bool {
	if r.First != o.First || r.PageSize != o.PageSize || r.Preview != o.Preview || !maps.Equal(r.Rects, o.Rects) || !slices.Equal(r.Order, o.Order) || !slices.Equal(r.Splits, o.Splits) {
		return false
	}
	if r.Floats != o.Floats || (r.Strip == nil) != (o.Strip == nil) || r.Strip != nil && *r.Strip != *o.Strip {
		return false
	}
	if (r.Master == nil) != (o.Master == nil) {
		return false
	}
	return r.Master == nil || *r.Master == *o.Master
}

// Ratio limits a split ratio to the room the daemon allows.
func Ratio(r float64) float64 { return min(max(r, 0.12), 0.88) }

// Compute lays out in.
func Compute(in Input) Result {
	res := Result{Rects: map[string]Rect{}}
	if in.W <= 0 || in.H <= 0 {
		return res
	}
	g := in.Gap / 2
	area := Rect{in.Outer - g, in.Outer - g, in.W - 2*in.Outer + in.Gap, in.H - 2*in.Outer + in.Gap}
	if area.W <= 0 || area.H <= 0 {
		return res
	}
	inset := func(r Rect) Rect {
		return Rect{r.X + g, r.Y + g, max(r.W-in.Gap, 0), max(r.H-in.Gap, 0)}
	}
	if in.Zoomed != "" && slices.Contains(in.Panes, in.Zoomed) {
		res.Rects[in.Zoomed] = inset(area)
		res.Order = []string{in.Zoomed}
		return res
	}
	var float []string
	if ar := in.Arrange; ar != nil && len(ar.Rects) > 0 && ar.Box.W > 0 && ar.Box.H > 0 {
		sx, sy := area.W/float32(ar.Box.W), area.H/float32(ar.Box.H)
		cell := func(c session.ArrangeRect) Rect {
			return Rect{area.X + float32(c.X-ar.Box.X)*sx, area.Y + float32(c.Y-ar.Box.Y)*sy, float32(c.W) * sx, float32(c.H) * sy}
		}
		floats := map[string]bool{}
		for _, id := range ar.Float {
			floats[id] = true
		}
		scrolled := 0
		if ar.Strip != nil {
			scrolled = ar.Strip.Offset
			res.Strip = &Strip{Offset: float32(scrolled) * sx, Cells: scrolled, Cell: sx, Width: float32(ar.Strip.Width) * sx, View: area.W}
		}
		for _, id := range in.Panes {
			if c, ok := ar.Rects[id]; ok && !floats[id] {
				c.X += scrolled
				res.Rects[id] = inset(cell(c))
				res.Order = append(res.Order, id)
			}
		}
		over := cell
		if box := (cells.Rect{X: ar.Box.X, Y: ar.Box.Y, W: in.Cols, H: in.Rows}); !ar.TUI && in.Cols > 0 && in.Rows > 0 && (box.W != ar.Box.W || box.H != ar.Box.H) {
			cw, ch := area.W/float32(box.W), area.H/float32(box.H)
			over = func(c session.ArrangeRect) Rect {
				r := cells.FitReach(cells.Rect{X: c.X, Y: c.Y, W: c.W, H: c.H}, box)
				return Rect{area.X + float32(r.X-box.X)*cw, area.Y + float32(r.Y-box.Y)*ch, float32(r.W) * cw, float32(r.H) * ch}
			}
		}
		for _, id := range ar.Float {
			if c, ok := ar.Rects[id]; ok && slices.Contains(in.Panes, id) {
				res.Rects[id] = inset(over(c))
				float = append(float, id)
			}
		}
		if m := ar.Master; m != nil && len(res.Order) > 1 {
			res.Master = masterBar(m, ar.Box, area, in.Gap)
		}
		if len(res.Order) > 0 || len(float) == len(in.Panes) {
			res.Order, res.Floats = append(res.Order, float...), len(float)
			return res
		}
	}
	switch {
	case in.Tree != nil && !in.Tree.Leaf() && len(in.Panes) > 1:
		tile(in.Tree, area, "", in, inset, &res)
	default:
		tiled := slices.DeleteFunc(slices.Clone(in.Panes), func(id string) bool { return slices.Contains(float, id) })
		if len(tiled) == 0 {
			break
		}
		id := tiled[0]
		if slices.Contains(tiled, in.Focus) {
			id = in.Focus
		}
		res.Rects[id] = inset(area)
		res.Order = append(res.Order, id)
	}
	res.Order, res.Floats = append(res.Order, float...), len(float)
	return res
}

// Picture lays out in as Compute does for a small drawing of the workspace:
// a strip wider than the stage is drawn whole, its columns made narrower.
func Picture(in Input) Result {
	res := Compute(in)
	if res.Strip == nil {
		return res
	}
	k := float32(1)
	if res.Strip.Width > res.Strip.View {
		k = res.Strip.View / res.Strip.Width
	}
	g := in.Gap
	for _, id := range res.Order[:len(res.Order)-res.Floats] {
		r := res.Rects[id]
		r.X, r.W = (r.X-in.Outer)*k+in.Outer, max((r.W+g)*k-g, 1)
		res.Rects[id] = r
	}
	res.Strip = nil
	return res
}

func tile(l *proto.Layout, r Rect, path string, in Input, inset func(Rect) Rect, res *Result) {
	if l.Leaf() {
		if slices.Contains(in.Panes, l.Pane) {
			res.Rects[l.Pane] = inset(r)
			res.Order = append(res.Order, l.Pane)
		}
		return
	}
	ratio := l.Ratio
	if ratio <= 0 || ratio >= 1 {
		ratio = 0.5
	}
	ra, rb := r, r
	sp := Split{Path: path, Row: l.Row, Ratio: ratio}
	if l.Row {
		ra.W = r.W * float32(ratio)
		rb.X, rb.W = r.X+ra.W, r.W-ra.W
		sp.Span = r.W
		sp.Bar = Rect{rb.X - in.Gap/2, r.Y + in.Gap/2, in.Gap, max(r.H-in.Gap, 0)}
	} else {
		ra.H = r.H * float32(ratio)
		rb.Y, rb.H = r.Y+ra.H, r.H-ra.H
		sp.Span = r.H
		sp.Bar = Rect{r.X + in.Gap/2, rb.Y - in.Gap/2, max(r.W-in.Gap, 0), in.Gap}
	}
	sp.A, sp.B = firstPane(l.A), firstPane(l.B)
	res.Splits = append(res.Splits, sp)
	tile(l.A, ra, path+"a", in, inset, res)
	tile(l.B, rb, path+"b", in, inset, res)
}

func masterBar(m *session.MasterLine, box session.ArrangeRect, area Rect, gap float32) *Master {
	out := &Master{Vertical: m.Vertical, Before: m.Before}
	if m.Vertical {
		if box.W <= 0 {
			return nil
		}
		at := area.X + float32(m.At-box.X)*area.W/float32(box.W)
		out.Span = area.W
		out.Share = float64(at-area.X) / float64(area.W)
		out.Bar = Rect{at - gap/2, area.Y + gap/2, gap, max(area.H-gap, 0)}
	} else {
		if box.H <= 0 {
			return nil
		}
		at := area.Y + float32(m.At-box.Y)*area.H/float32(box.H)
		out.Span = area.H
		out.Share = float64(at-area.Y) / float64(area.H)
		out.Bar = Rect{area.X + gap/2, at - gap/2, max(area.W-gap, 0), gap}
	}
	if !m.Before {
		out.Share = 1 - out.Share
	}
	return out
}

func firstPane(tree *proto.Layout) string {
	for tree != nil {
		if tree.Leaf() {
			return tree.Pane
		}
		tree = tree.A
	}
	return ""
}

// WithRatio copies the path to one split and shares unchanged subtrees.
func WithRatio(tree *proto.Layout, path string, ratio float64) *proto.Layout {
	if tree == nil || tree.Leaf() {
		return tree
	}
	next := *tree
	if path == "" {
		next.Ratio = Ratio(ratio)
	} else if path[0] == 'a' {
		next.A = WithRatio(tree.A, path[1:], ratio)
	} else {
		next.B = WithRatio(tree.B, path[1:], ratio)
	}
	if next == *tree {
		return tree
	}
	return &next
}

// SameTree tells whether two trees split alike, ratios included.
func SameTree(a, b *proto.Layout) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	if a.Pane != b.Pane || a.Row != b.Row || a.Ratio != b.Ratio {
		return false
	}
	return SameTree(a.A, b.A) && SameTree(a.B, b.B)
}
