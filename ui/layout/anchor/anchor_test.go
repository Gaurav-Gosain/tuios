package anchor

import (
	"testing"

	"tuios.dev/cell"
)

var screen = cell.Rect{W: 80, H: 24}

type grid map[[2]int]int

func (g grid) Cost(x, y int) int { return g[[2]int{x, y}] }

// TestFitPrefersFirstPlace puts a menu below its anchor when nothing is in
// the way.
func TestFitPrefersFirstPlace(t *testing.T) {
	r, pl := Fit(Spec{Anchor: cell.Rect{X: 10, Y: 5, W: 4, H: 1}, W: 20, H: 6, Bounds: screen}, None{})
	if pl != (Place{Below, Start}) || r != (cell.Rect{X: 10, Y: 6, W: 20, H: 6}) {
		t.Fatalf("got %v at %+v", pl, r)
	}
}

// TestFitFlipsAtTheEdge puts a menu above an anchor near the bottom, and
// moves it left at the right edge.
func TestFitFlipsAtTheEdge(t *testing.T) {
	r, pl := Fit(Spec{Anchor: cell.Rect{X: 70, Y: 22, W: 1, H: 1}, W: 20, H: 6, Bounds: screen}, None{})
	if pl.Side != Above {
		t.Fatalf("side %v, want above", pl.Side)
	}
	if r.X+r.W > screen.W || r.Y < 0 || r.Y+r.H > 22 {
		t.Fatalf("box %+v leaves the screen or covers the anchor", r)
	}
}

// TestFitAvoidsText moves a box off cells that hold text.
func TestFitAvoidsText(t *testing.T) {
	g := grid{}
	for x := 10; x < 30; x++ {
		for y := 6; y < 12; y++ {
			g[[2]int{x, y}] = CostGlyph
		}
	}
	_, pl := Fit(Spec{Anchor: cell.Rect{X: 10, Y: 12, W: 4, H: 1}, W: 20, H: 6, Bounds: screen, Prefer: []Place{{Above, Start}, {Below, Start}}}, g)
	if pl.Side != Below {
		t.Fatalf("side %v: the box covers text above", pl.Side)
	}
}

// TestFitNeverCoversAvoid keeps a tooltip off the pointer cell.
func TestFitNeverCoversAvoid(t *testing.T) {
	ptr := cell.Rect{X: 12, Y: 4, W: 1, H: 1}
	r, _ := Fit(Spec{Anchor: cell.Rect{X: 10, Y: 5, W: 6, H: 1}, W: 12, H: 1, Bounds: screen, Prefer: Tip, Avoid: ptr}, None{})
	if !r.Intersect(ptr).Empty() {
		t.Fatalf("box %+v covers the pointer", r)
	}
}

// TestCellsCost reads glyphs, fills and clickable regions from a buffer.
func TestCellsCost(t *testing.T) {
	tab := cell.NewTable()
	b := cell.NewBuffer(4, 1, tab)
	st := tab.Style(cell.Style{Bg: cell.RGB(1, 2, 3)})
	b.SetString(0, 0, "a", 0)
	b.Set(1, 0, cell.BlankStyle(st))
	c := Cells{Buf: b, Clickable: func(x, y int) bool { return x == 0 }}
	if got := []int{c.Cost(0, 0), c.Cost(1, 0), c.Cost(2, 0), c.Cost(9, 0)}; got[0] != 2*CostGlyph || got[1] != CostPainted || got[2] != 0 || got[3] != 0 {
		t.Fatalf("costs %v", got)
	}
}

// BenchmarkFit places a menu over a drawn screen.
func BenchmarkFit(b *testing.B) {
	tab := cell.NewTable()
	buf := cell.NewBuffer(132, 40, tab)
	for y := range 40 {
		buf.SetString(0, y, "some text across the row to make the plane busy", 0)
	}
	s := Spec{Anchor: cell.Rect{X: 100, Y: 20, W: 1, H: 1}, W: 26, H: 9, Bounds: cell.Rect{W: 132, H: 40}}
	p := Cells{Buf: buf}
	b.ReportAllocs()
	for b.Loop() {
		Fit(s, p)
	}
}
