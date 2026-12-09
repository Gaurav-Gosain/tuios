package layout_test

import (
	"fmt"
	"sort"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/layout"
)

func columnsTree(n int, bounds layout.Rect, gap int) *layout.BSPTree {
	tree := layout.NewBSPTree()
	tree.AutoScheme = layout.SchemeColumns
	for i := 1; i <= n; i++ {
		tree.InsertWindow(i, i-1, layout.SplitNone, 0, bounds, gap)
	}
	return tree
}

func columnsOf(tree *layout.BSPTree, bounds layout.Rect, gap int) []layout.Rect {
	rects := tree.ApplyLayout(bounds, gap)
	out := make([]layout.Rect, 0, len(rects))
	for _, r := range rects {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].X != out[j].X {
			return out[i].X < out[j].X
		}
		return out[i].Y < out[j].Y
	})
	return out
}

func firstSplit(node *layout.TileNode, kind layout.SplitType) *layout.TileNode {
	if node == nil || node.IsLeaf() {
		return nil
	}
	if node.SplitType == kind {
		return node
	}
	if found := firstSplit(node.Left, kind); found != nil {
		return found
	}
	return firstSplit(node.Right, kind)
}

func assertEqualColumns(t *testing.T, cols []layout.Rect, bounds layout.Rect, gap int, what string) {
	t.Helper()
	n := len(cols)
	want := (bounds.W - (n-1)*gap) / n
	for i, c := range cols {
		if c.H != bounds.H || c.Y != bounds.Y {
			t.Errorf("%s: column %d is %dx%d at y=%d, want full height %d at y=%d", what, i, c.W, c.H, c.Y, bounds.H, bounds.Y)
		}
		if c.W < want-1 || c.W > want+1 {
			t.Errorf("%s: column %d is %d wide, want %d±1 (%v)", what, i, c.W, want, cols)
		}
	}
}

// TestColumns_EqualWidthsAsPanesAreAdded is the scheme's promise: every
// auto-inserted pane is a new full-height column, and N columns each take 1/N
// of the width, not the 50/25/25 a chain of 0.5 splits would give.
func TestColumns_EqualWidthsAsPanesAreAdded(t *testing.T) {
	bounds := layout.Rect{X: 0, Y: 0, W: 300, H: 60}
	for _, gap := range []int{0, 1} {
		for n := 1; n <= 6; n++ {
			t.Run(fmt.Sprintf("gap=%d/n=%d", gap, n), func(t *testing.T) {
				tree := columnsTree(n, bounds, gap)
				checkTree(t, tree, "after inserts")
				cols := columnsOf(tree, bounds, gap)
				if len(cols) != n {
					t.Fatalf("got %d panes, want %d", len(cols), n)
				}
				assertEqualColumns(t, cols, bounds, gap, "after inserts")
			})
		}
	}
}

// TestColumns_RedistributeOnClose: closing a column hands its width back to
// the others equally rather than to its former sibling alone.
func TestColumns_RedistributeOnClose(t *testing.T) {
	bounds := layout.Rect{X: 0, Y: 0, W: 300, H: 60}
	for _, victim := range []int{1, 2, 4} {
		t.Run(fmt.Sprintf("close=%d", victim), func(t *testing.T) {
			tree := columnsTree(4, bounds, 1)
			tree.RemoveWindow(victim)
			checkTree(t, tree, "after remove")
			cols := columnsOf(tree, bounds, 1)
			if len(cols) != 3 {
				t.Fatalf("got %d panes, want 3", len(cols))
			}
			assertEqualColumns(t, cols, bounds, 1, "after remove")
		})
	}
}

// TestColumns_ManualResizeSurvivesUntilNextChange: a dragged separator keeps
// its place until a pane is added or removed, at which point the columns are
// equal again.
func TestColumns_ManualResizeSurvivesUntilNextChange(t *testing.T) {
	bounds := layout.Rect{X: 0, Y: 0, W: 300, H: 60}
	tree := columnsTree(3, bounds, 1)

	tree.Root.SplitRatio = 5.0 / 6.0
	cols := columnsOf(tree, bounds, 1)
	if cols[2].W >= 60 {
		t.Fatalf("manual ratio ignored: rightmost column is %d wide", cols[2].W)
	}

	tree.InsertWindow(4, 3, layout.SplitNone, 0, bounds, 1)
	assertEqualColumns(t, columnsOf(tree, bounds, 1), bounds, 1, "after insert")
}

// TestColumns_ForcedHorizontalSplitStaysInsideColumn: ctrl+b - stacks the new
// pane under its target inside that column, the column count and widths do not
// change, and a later auto-insert is still a full-height column even though the
// most recent pane is only half a column tall.
func TestColumns_ForcedHorizontalSplitStaysInsideColumn(t *testing.T) {
	bounds := layout.Rect{X: 0, Y: 0, W: 300, H: 60}
	tree := columnsTree(3, bounds, 1)

	tree.InsertWindowWithPreselection(4, 2, layout.PreselectionDown, bounds, 1)
	checkTree(t, tree, "after stack")
	rects := tree.ApplyLayout(bounds, 1)
	top, bottom := rects[2], rects[4]
	if top.X != bottom.X || top.W != bottom.W {
		t.Errorf("stacked panes should share a column: %v vs %v", top, bottom)
	}
	if bottom.Y <= top.Y {
		t.Errorf("preselect down should put the new pane below: %v vs %v", top, bottom)
	}
	if top.H+bottom.H+1 != bounds.H {
		t.Errorf("stack should fill the column height: %d+%d+gap != %d", top.H, bottom.H, bounds.H)
	}
	for _, id := range []int{1, 3} {
		if rects[id].H != bounds.H {
			t.Errorf("column %d should still be full height, got %v", id, rects[id])
		}
	}
	want := (bounds.W - 2) / 3
	for _, id := range []int{1, 2, 3} {
		if w := rects[id].W; w < want-1 || w > want+1 {
			t.Errorf("column %d is %d wide, want %d±1", id, w, want)
		}
	}

	tree.InsertWindow(5, 4, layout.SplitNone, 0, bounds, 1)
	checkTree(t, tree, "after fourth column")
	rects = tree.ApplyLayout(bounds, 1)
	if rects[5].H != bounds.H {
		t.Errorf("auto-insert after a stack should be a full-height column, got %v", rects[5])
	}
	want = (bounds.W - 3) / 4
	for _, id := range []int{1, 2, 3, 5} {
		if w := rects[id].W; w < want-1 || w > want+1 {
			t.Errorf("column %d is %d wide, want %d±1", id, w, want)
		}
	}
	if rects[2].W != rects[4].W {
		t.Errorf("stacked panes drifted apart: %v vs %v", rects[2], rects[4])
	}
}

// TestColumns_EqualizeRatiosIsColumnAware: ctrl+b = under the columns scheme
// gives thirds, not the 50/25/25 that setting every ratio to 0.5 would.
func TestColumns_EqualizeRatiosIsColumnAware(t *testing.T) {
	bounds := layout.Rect{X: 0, Y: 0, W: 300, H: 60}
	tree := columnsTree(3, bounds, 0)
	tree.Root.SplitRatio = 0.5
	tree.Root.Left.SplitRatio = 0.9
	tree.EqualizeRatios()
	assertEqualColumns(t, columnsOf(tree, bounds, 0), bounds, 0, "after equalize")
}

// TestColumns_EqualizeRatiosResetsStackHeights: opening and closing panes
// leaves the heights inside a stacked column as the user set them, and the
// explicit equalize resets them along with the column widths.
func TestColumns_EqualizeRatiosResetsStackHeights(t *testing.T) {
	bounds := layout.Rect{X: 0, Y: 0, W: 300, H: 60}
	tree := columnsTree(3, bounds, 0)
	tree.InsertWindow(4, 2, layout.SplitHorizontal, 0, bounds, 0)
	stack := firstSplit(tree.Root, layout.SplitHorizontal)
	if stack == nil {
		t.Fatal("the forced top/bottom split made no horizontal node")
	}
	stack.SplitRatio = 0.8

	tree.InsertWindow(5, 4, layout.SplitNone, 0, bounds, 0)
	tree.RemoveWindow(5)
	if stack.SplitRatio != 0.8 {
		t.Errorf("an insert and a remove changed the stack's heights to %v, want 0.8", stack.SplitRatio)
	}

	tree.Root.SplitRatio = 0.9
	tree.EqualizeRatios()
	if stack.SplitRatio != 0.5 {
		t.Errorf("equalize left the stack's heights at %v, want 0.5", stack.SplitRatio)
	}
	rects := tree.ApplyLayout(bounds, 0)
	for _, id := range []int{1, 3} {
		if w := rects[id].W; w < 99 || w > 101 {
			t.Errorf("after equalize: column of window %d is %d wide, want 100±1", id, w)
		}
	}
	if rects[2].H != rects[4].H {
		t.Errorf("after equalize: stacked panes are %d and %d tall, want equal", rects[2].H, rects[4].H)
	}
}

// TestColumns_ASplitInsideAStackIsNotAColumn: a column is what the root
// reaches through side-by-side splits alone. A side-by-side split inside a
// stack shares that column's width, so it neither widens the column nor has
// its own ratio moved when panes open and close.
func TestColumns_ASplitInsideAStackIsNotAColumn(t *testing.T) {
	bounds := layout.Rect{X: 0, Y: 0, W: 300, H: 60}
	tree := columnsTree(2, bounds, 0)
	tree.InsertWindow(3, 1, layout.SplitHorizontal, 0, bounds, 0)
	tree.InsertWindow(4, 1, layout.SplitVertical, 0, bounds, 0)
	inner := firstSplit(firstSplit(tree.Root, layout.SplitHorizontal), layout.SplitVertical)
	if inner == nil {
		t.Fatal("the split inside the stack made no vertical node under it")
	}
	inner.SplitRatio = 0.3

	rects := tree.ApplyLayout(bounds, 0)
	if w := rects[2].W; w < 149 || w > 151 {
		t.Errorf("two columns: the unstacked column is %d wide, want 150±1 (%v)", w, rects)
	}
	if w := rects[3].W; w < 149 || w > 151 {
		t.Errorf("two columns: the bottom of the stacked column is %d wide, want 150±1 (%v)", w, rects)
	}

	tree.InsertWindow(5, 4, layout.SplitNone, 0, bounds, 0)
	rects = tree.ApplyLayout(bounds, 0)
	for _, id := range []int{2, 3, 5} {
		if w := rects[id].W; w < 99 || w > 101 {
			t.Errorf("three columns: window %d is %d wide, want 100±1 (%v)", id, w, rects)
		}
	}
	if rects[5].H != bounds.H {
		t.Errorf("the new pane is %d tall, want the full height %d", rects[5].H, bounds.H)
	}
	if got := rects[1].W + rects[4].W; got < 99 || got > 101 {
		t.Errorf("the split inside the stack spans %d, want its column's 100±1 (%v)", got, rects)
	}
	if inner.SplitRatio != 0.3 {
		t.Errorf("an insert moved the split inside the stack to %v, want 0.3", inner.SplitRatio)
	}
}

// TestColumns_AdoptedOnATreeAnotherSchemeBuilt: set_tiling_scheme_columns on a
// workspace already tiled moves nothing by itself. The next pane then joins as
// a full-height column, and the columns the root reaches are equal widths.
func TestColumns_AdoptedOnATreeAnotherSchemeBuilt(t *testing.T) {
	bounds := layout.Rect{X: 0, Y: 0, W: 300, H: 60}
	tree := layout.NewBSPTree()
	tree.AutoScheme = layout.SchemeSpiral
	for i := 1; i <= 4; i++ {
		tree.InsertWindow(i, i-1, layout.SplitNone, 0, bounds, 0)
	}
	before := tree.ApplyLayout(bounds, 0)

	tree.AutoScheme = layout.SchemeColumns
	after := tree.ApplyLayout(bounds, 0)
	for id, r := range before {
		if after[id] != r {
			t.Errorf("changing the scheme alone moved window %d from %v to %v", id, r, after[id])
		}
	}

	tree.InsertWindow(5, 4, layout.SplitNone, 0, bounds, 0)
	rects := tree.ApplyLayout(bounds, 0)
	if rects[5].H != bounds.H || rects[5].X+rects[5].W != bounds.W {
		t.Errorf("the new pane is %v, want a full-height column at the right edge", rects[5])
	}
	columns := 0
	for node := tree.Root; node != nil && !node.IsLeaf() && node.SplitType == layout.SplitVertical; node = node.Left {
		columns++
	}
	columns++
	want := bounds.W / columns
	if w := rects[5].W; w < want-1 || w > want+1 {
		t.Errorf("the new pane is %d wide, want %d±1 for %d columns (%v)", w, want, columns, rects)
	}
	if w := rects[1].W; w < want-1 || w > want+1 {
		t.Errorf("the first column is %d wide, want %d±1 for %d columns (%v)", w, want, columns, rects)
	}
}

// TestColumns_RotateSplitRebalances: a column's split holds a share such as
// 3/4, which as a top/bottom split would leave a strip a quarter of the screen
// tall. Rotating to top/bottom halves the stack and the columns left are
// equal; rotating back makes every pane an equal column again. Under spiral
// the same rotate keeps the ratio the split had.
func TestColumns_RotateSplitRebalances(t *testing.T) {
	bounds := layout.Rect{X: 0, Y: 0, W: 300, H: 60}
	tree := columnsTree(4, bounds, 0)

	tree.RotateSplit(4)
	rects := tree.ApplyLayout(bounds, 0)
	if rects[4].W != bounds.W || rects[4].H != bounds.H/2 {
		t.Errorf("after rotate: the rotated pane is %v, want the bottom half of the screen", rects[4])
	}
	for _, id := range []int{1, 2, 3} {
		if w := rects[id].W; w < 99 || w > 101 {
			t.Errorf("after rotate: window %d is %d wide, want 100±1 (%v)", id, w, rects)
		}
	}

	tree.RotateSplit(4)
	assertEqualColumns(t, columnsOf(tree, bounds, 0), bounds, 0, "after rotating back")

	inner := columnsTree(4, bounds, 0)
	inner.RotateSplit(2)
	rects = inner.ApplyLayout(bounds, 0)
	if rects[1].H != rects[2].H || rects[1].W != rects[2].W {
		t.Errorf("after rotating an inner split: the stacked panes are %v and %v, want equal halves of a column", rects[1], rects[2])
	}
	for _, id := range []int{1, 3, 4} {
		if w := rects[id].W; w < 99 || w > 101 {
			t.Errorf("after rotating an inner split: window %d is %d wide, want 100±1 for three columns (%v)", id, w, rects)
		}
	}

	spiral := layout.NewBSPTree()
	spiral.AutoScheme = layout.SchemeSpiral
	spiral.InsertWindow(1, 0, layout.SplitNone, 0, bounds, 0)
	spiral.InsertWindow(2, 1, layout.SplitNone, 0, bounds, 0)
	spiral.Root.SplitRatio = 0.75
	spiral.RotateSplit(2)
	if spiral.Root.SplitRatio != 0.75 {
		t.Errorf("spiral: rotate changed the ratio to %v, want 0.75", spiral.Root.SplitRatio)
	}
}

// TestColumns_OtherSchemesUnaffected: under each of the other four schemes an
// insert splits the focused pane and leaves every ratio where it was, and a
// remove does the same. The columns scheme runs through the same steps as the
// positive half: there the insert re-roots the tree and moves the ratios.
func TestColumns_OtherSchemesUnaffected(t *testing.T) {
	bounds := layout.Rect{X: 0, Y: 0, W: 300, H: 60}
	steps := func(scheme layout.AutoScheme) (rerooted bool, afterInsert, afterRemove float64) {
		tree := layout.NewBSPTree()
		tree.AutoScheme = scheme
		tree.InsertWindow(1, 0, layout.SplitNone, 0, bounds, 0)
		tree.InsertWindow(2, 1, layout.SplitNone, 0, bounds, 0)
		root := tree.Root
		root.SplitRatio = 0.3
		tree.InsertWindow(3, 2, layout.SplitNone, 0, bounds, 0)
		rerooted = tree.Root != root
		afterInsert = root.SplitRatio
		tree.RemoveWindow(3)
		return rerooted, afterInsert, tree.Root.SplitRatio
	}

	for _, scheme := range []layout.AutoScheme{layout.SchemeSpiral, layout.SchemeLongestSide, layout.SchemeAlternate, layout.SchemeSmartSplit} {
		t.Run(scheme.String(), func(t *testing.T) {
			rerooted, afterInsert, afterRemove := steps(scheme)
			if rerooted {
				t.Error("an insert replaced the root, want a split of the focused pane")
			}
			if afterInsert != 0.3 {
				t.Errorf("an insert changed the root ratio to %v, want 0.3", afterInsert)
			}
			if afterRemove != 0.3 {
				t.Errorf("a remove changed the root ratio to %v, want 0.3", afterRemove)
			}
		})
	}

	t.Run("columns", func(t *testing.T) {
		rerooted, afterInsert, afterRemove := steps(layout.SchemeColumns)
		if !rerooted {
			t.Error("an insert kept the old root, want the new pane joined at the root")
		}
		if afterInsert != 0.5 {
			t.Errorf("an insert left the old root's ratio at %v, want 0.5 for two of three columns", afterInsert)
		}
		if afterRemove != 0.5 {
			t.Errorf("a remove left the root ratio at %v, want 0.5 for two columns", afterRemove)
		}
	})
}

// TestColumns_RoundTripsThroughSerialization: the scheme survives a session
// save and restore.
func TestColumns_RoundTripsThroughSerialization(t *testing.T) {
	bounds := layout.Rect{X: 0, Y: 0, W: 300, H: 60}
	tree := columnsTree(3, bounds, 0)
	restored := tree.Serialize().Deserialize()
	if restored.AutoScheme != layout.SchemeColumns {
		t.Fatalf("scheme lost in round trip: %v", restored.AutoScheme)
	}
	if restored.NextSplitDirection(3, bounds, 0) != "V" {
		t.Errorf("columns should always predict a vertical split")
	}
	restored.InsertWindow(4, 3, layout.SplitNone, 0, bounds, 0)
	assertEqualColumns(t, columnsOf(restored, bounds, 0), bounds, 0, "after restore+insert")
}
