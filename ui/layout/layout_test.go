package layout

import (
	"testing"

	"tuios.dev/cell"
)

func TestRowGrowsAndCaps(t *testing.T) {
	r := cell.Rect{X: 2, Y: 1, W: 50, H: 10}
	got := Row(r, 2, []Item{{Min: 10, Grow: 1}, {Min: 10, Max: 12, Grow: 1}, {Min: 6}}, nil)
	want := []cell.Rect{{X: 2, Y: 1, W: 28, H: 10}, {X: 32, Y: 1, W: 12, H: 10}, {X: 46, Y: 1, W: 6, H: 10}}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("item %d: got %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestRowDropsLowestPriorityFirst(t *testing.T) {
	r := cell.Rect{W: 30, H: 1}
	got := Row(r, 1, []Item{{Min: 12, Priority: 3}, {Min: 12, Priority: 1}, {Min: 12, Priority: 2}}, nil)
	if got[1] != (cell.Rect{}) {
		t.Fatalf("the lowest priority item stays: %+v", got[1])
	}
	if got[0].W != 12 || got[2].X != 13 {
		t.Fatalf("the rest do not close the gap: %+v", got)
	}
}

func TestRowNeverOverlapsOrLeaves(t *testing.T) {
	items := []Item{{Min: 20, Grow: 2, Priority: 3}, {Min: 14, Grow: 1, Priority: 1}, {Min: 9, Max: 30, Grow: 1, Priority: 2}}
	for w := range 90 {
		r := cell.Rect{X: 3, W: w, H: 1}
		got := Row(r, 2, items, nil)
		end := r.X
		for _, g := range got {
			if g.Empty() {
				continue
			}
			if g.X < end {
				t.Fatalf("width %d: %+v overlaps the item before it", w, got)
			}
			end = g.X + g.W
		}
		if end > r.X+r.W {
			t.Fatalf("width %d: %+v leaves the row", w, got)
		}
	}
}

func TestColumnAndFits(t *testing.T) {
	got := Column(cell.Rect{Y: 2, W: 8, H: 9}, 1, []Item{{Min: 3}, {Min: 3, Grow: 1}}, nil)
	if got[0] != (cell.Rect{Y: 2, W: 8, H: 3}) || got[1] != (cell.Rect{Y: 6, W: 8, H: 5}) {
		t.Fatalf("got %+v", got)
	}
	if Fits(6, 1, []Item{{Min: 3}, {Min: 3}}) || !Fits(7, 1, []Item{{Min: 3}, {Min: 3}}) {
		t.Fatal("Fits counts the gap wrong")
	}
	if Inset(cell.Rect{W: 10, H: 4}, 1, 2, 1, 2) != (cell.Rect{X: 2, Y: 1, W: 6, H: 2}) {
		t.Fatal("Inset")
	}
}

func TestGridAndPack(t *testing.T) {
	cols := Grid(cell.Rect{X: 2, Y: 1, W: 76, H: 20}, 2, 30, 4, nil)
	if len(cols) != 2 || cols[0].W != 37 || cols[1].X+cols[1].W != 78 {
		t.Fatalf("grid: %+v", cols)
	}
	got := Pack(cols, 2, []int{12, 8, 6, 9, 30}, nil)
	want := []cell.Rect{{X: 2, Y: 1, W: 37, H: 12}, {X: 41, Y: 1, W: 37, H: 8}, {X: 41, Y: 11, W: 37, H: 6}, {}, {}}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("box %d: got %+v, want %+v", i, got[i], want[i])
		}
	}
}

func BenchmarkRow(b *testing.B) {
	items := []Item{{Min: 20, Grow: 2, Priority: 3}, {Min: 14, Grow: 1, Priority: 1}, {Min: 9, Max: 30, Grow: 1, Priority: 2}}
	out := make([]cell.Rect, 0, 3)
	b.ReportAllocs()
	for b.Loop() {
		out = Row(cell.Rect{W: 120, H: 30}, 2, items, out)
	}
}
