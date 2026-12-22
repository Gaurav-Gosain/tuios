package app

import "testing"

// TestASwapMovesTheDeferredSizesWithThePanes checks that a swap made while a
// terminal resize still defers the panes' sizes leaves each pane with the size
// of its new slot once the sizes settle.
//
// The two panes must differ in size, or the test could not tell a deferred
// size of the old slot from one of the new slot.
func TestASwapMovesTheDeferredSizesWithThePanes(t *testing.T) {
	m := gapTestOS(t, 3)
	m.UseBSPLayout = true
	m.TileAllWindows()
	a, b := m.Windows[0], m.Windows[1]
	sizeA, sizeB := [2]int{a.Width, a.Height}, [2]int{b.Width, b.Height}
	if sizeA == sizeB {
		t.Fatalf("both panes are %v, so this run tests nothing", sizeA)
	}
	m.PendingResizes = map[string][2]int{a.ID: sizeA, b.ID: sizeB}

	m.SwapWindowsInstant(0, 1)
	m.ApplyPendingResizes()

	if got := [2]int{a.Width, a.Height}; got != sizeB {
		t.Errorf("the first pane is %v after the settle, want the size of its new slot %v", got, sizeB)
	}
	if got := [2]int{b.Width, b.Height}; got != sizeA {
		t.Errorf("the second pane is %v after the settle, want the size of its new slot %v", got, sizeA)
	}
}
