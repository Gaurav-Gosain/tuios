package layout

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func leaf(id string) *proto.Layout { return &proto.Layout{Pane: id} }

func TestOnePaneFillsTheStage(t *testing.T) {
	r := Compute(Input{Panes: []string{"p1"}, W: 1000, H: 600, Gap: 8, Outer: 8})
	if got, want := r.Rects["p1"], (Rect{8, 8, 984, 584}); got != want {
		t.Fatalf("rect %v, want %v", got, want)
	}
}

func TestSplitTreeLeavesAGapBetweenPanes(t *testing.T) {
	tree := &proto.Layout{Row: true, Ratio: 0.5, A: leaf("a"), B: &proto.Layout{Ratio: 0.5, A: leaf("b"), B: leaf("c")}}
	r := Compute(Input{Tree: tree, Panes: []string{"a", "b", "c"}, W: 1016, H: 616, Gap: 8, Outer: 8})
	a, b, c := r.Rects["a"], r.Rects["b"], r.Rects["c"]
	if a.X != 8 || a.Y != 8 || a.H != 600 {
		t.Fatalf("a %v", a)
	}
	if gap := b.X - (a.X + a.W); gap != 8 {
		t.Fatalf("gap between a and b is %v: a %v b %v", gap, a, b)
	}
	if gap := c.Y - (b.Y + b.H); gap != 8 {
		t.Fatalf("gap between b and c is %v: b %v c %v", gap, b, c)
	}
	if right := c.X + c.W; right != 1008 {
		t.Fatalf("right edge %v", right)
	}
	if len(r.Splits) != 2 || r.Splits[0].A != "a" || r.Splits[0].B != "b" || r.Splits[1].Path != "b" {
		t.Fatalf("splits %+v", r.Splits)
	}
	if bar := r.Splits[0].Bar; bar.X != a.X+a.W || bar.W != 8 {
		t.Fatalf("bar %v does not fill the gap after %v", bar, a)
	}
}

func TestZoomedPaneHidesTheOthers(t *testing.T) {
	tree := &proto.Layout{Row: true, A: leaf("a"), B: leaf("b")}
	r := Compute(Input{Tree: tree, Panes: []string{"a", "b"}, Zoomed: "b", W: 400, H: 300, Gap: 8, Outer: 8})
	if _, ok := r.Rects["a"]; ok || len(r.Splits) != 0 {
		t.Fatalf("zoom kept a: %+v", r)
	}
	if r.Rects["b"] != (Rect{8, 8, 384, 284}) {
		t.Fatalf("b %v", r.Rects["b"])
	}
}

func TestArrangeScalesCellsAndFloatsOnTop(t *testing.T) {
	ar := &proto.Arrange{
		Box: session.ArrangeRect{W: 100, H: 50},
		Rects: map[string]session.ArrangeRect{
			"m": {X: 0, Y: 0, W: 60, H: 50},
			"s": {X: 60, Y: 0, W: 40, H: 50},
			"f": {X: 10, Y: 10, W: 20, H: 10},
		},
		Float:  []string{"f"},
		Master: &session.MasterLine{Vertical: true, At: 60, Before: true},
	}
	r := Compute(Input{Arrange: ar, Panes: []string{"m", "s", "f"}, W: 1008, H: 508, Gap: 8, Outer: 8})
	if got := r.Order; len(got) != 3 || got[2] != "f" {
		t.Fatalf("order %v", got)
	}
	if m := r.Rects["m"]; m.X != 8 || m.W != 592 {
		t.Fatalf("m %v", m)
	}
	if r.Master == nil || r.Master.Share != 0.6 {
		t.Fatalf("master %+v", r.Master)
	}
}

func TestWithRatioChangesOneSplit(t *testing.T) {
	tree := &proto.Layout{Row: true, Ratio: 0.5, A: leaf("a"), B: &proto.Layout{Ratio: 0.5, A: leaf("b"), B: leaf("c")}}
	got := WithRatio(tree, "b", 0.3)
	if got.A != tree.A || got.B.A != tree.B.A || WithRatio(got, "b", .3) != got {
		t.Fatal("drag copied unchanged branches")
	}
	if got.Ratio != 0.5 || got.B.Ratio != 0.3 || tree.B.Ratio != 0.5 {
		t.Fatalf("got %+v, tree %+v", got.B, tree.B)
	}
	if !SameTree(tree, tree.Clone()) || SameTree(tree, got) {
		t.Fatal("SameTree")
	}
}

func TestResultEqual(t *testing.T) {
	in := Input{Tree: &proto.Layout{Row: true, A: leaf("a"), B: leaf("b")}, Panes: []string{"a", "b"}, W: 400, H: 300, Gap: 8, Outer: 8}
	if !Compute(in).Equal(Compute(in)) {
		t.Fatal("same input, unequal results")
	}
	in2 := in
	in2.W = 500
	if Compute(in).Equal(Compute(in2)) {
		t.Fatal("other size, equal results")
	}
}
