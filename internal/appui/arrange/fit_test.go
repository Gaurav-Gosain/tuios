package arrange

import (
	"math/rand/v2"
	"slices"
	"testing"
)

// TestFitLosesNoPane fits random layouts to random screens: each pane is in the
// layout or among the hidden ones, the pane in use shows, a pane that waits
// for the person hides after all others, and what shows has room.
func TestFitLosesNoPane(t *testing.T) {
	same, hides := 0, 0
	for seed := range uint64(400) {
		r := rand.New(rand.NewPCG(seed, 2))
		tree := ofDaemon(daemonTree(seed, 1+int(seed%9)).Root)
		box := Rect{W: MinW + float32(r.IntN(1500)), H: MinH + float32(r.IntN(1000))}
		focus, waits := name(1+r.IntN(1+int(seed%9))), name(1+r.IntN(1+int(seed%9)))
		fit, hidden := Fit(tree, focus, box, func(p string) bool { return p == waits })
		all := append(fit.Leaves(), hidden...)
		want := tree.Leaves()
		slices.Sort(all)
		slices.Sort(want)
		if !slices.Equal(all, want) {
			t.Fatalf("seed %d: %v became %v", seed, want, all)
		}
		if slices.Contains(hidden, focus) {
			t.Fatalf("seed %d: the pane in use hides", seed)
		}
		if n := len(fit.Leaves()); slices.Contains(hidden, waits) && n > 1 {
			t.Fatalf("seed %d: the waiting pane hides while %d others show", seed, n)
		}
		for p, f := range fit.Frames(box) {
			if f.W < MinW-1 || f.H < MinH-1 {
				t.Fatalf("seed %d: %s has %v of %v", seed, p, f, box)
			}
		}
		if fit == tree {
			same++
		}
		if len(hidden) > 0 {
			hides++
		}
	}
	if same < 40 || hides < 40 {
		t.Fatalf("%d layouts stay and %d hide panes: the screens do not cover both", same, hides)
	}
}

func TestWithGivesEqualRoom(t *testing.T) {
	var tree *Tree
	for i := range 5 {
		tree = tree.With(name(i))
	}
	if tree.With(name(2)) != tree {
		t.Error("a pane that is there changes the layout")
	}
	for p, f := range tree.Frames(Rect{W: 5000 + 4*Gap, H: 500}) {
		if f.W < 990 || f.W > 1010 {
			t.Errorf("%s is %v wide", p, f.W)
		}
	}
}
