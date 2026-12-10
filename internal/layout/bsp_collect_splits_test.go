package layout_test

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/layout"
)

func TestASplitTileWithNoRoomForADividerHasNoneOutsideIt(t *testing.T) {
	for _, tc := range []struct {
		name   string
		split  layout.SplitType
		bounds layout.Rect
	}{
		{"one row split top to bottom", layout.SplitHorizontal, layout.Rect{X: 59, Y: 17, W: 1, H: 1}},
		{"one column split side by side", layout.SplitVertical, layout.Rect{X: 59, Y: 17, W: 1, H: 1}},
		{"wide one row strip", layout.SplitHorizontal, layout.Rect{X: 10, Y: 5, W: 20, H: 1}},
		{"tall one column strip", layout.SplitVertical, layout.Rect{X: 10, Y: 5, W: 1, H: 20}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tree := layout.NewBSPTree()
			tree.InsertWindow(1, 0, layout.SplitNone, 0.5, tc.bounds, 1)
			tree.InsertWindow(2, 1, tc.split, 0.5, tc.bounds, 1)
			tree.InsertWindow(3, 2, tc.split, 0.5, tc.bounds, 1)

			roomy := layout.Rect{X: tc.bounds.X, Y: tc.bounds.Y, W: 40, H: 40}
			if got := len(tree.CollectSplits(roomy, 1)); got != 2 {
				t.Errorf("the same tree in a roomy tile %+v has %d splits, want 2", roomy, got)
			}

			b := tc.bounds
			for _, s := range tree.CollectSplits(b, 1) {
				lo, hi := b.Y, b.Y+b.H-1
				if s.Vertical {
					lo, hi = b.X, b.X+b.W-1
				}
				if s.Pos < lo || s.Pos > hi {
					t.Errorf("split %+v lies outside the tile %+v", s, b)
				}
			}
		})
	}
}
