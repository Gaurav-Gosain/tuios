package app

import (
	"slices"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/a11y"
)

// TestA11yTreeSaysEachMessageOnce: a new message goes to the screen reader
// in the next tree and not again. Negative control: drop the a11yHeard
// update from a11yNewMessages.
func TestA11yTreeSaysEachMessageOnce(t *testing.T) {
	m := newTestOS(newTestWindow(t, "probe-0001", 40, 10))
	m.ShowNotification("The build failed.", "error", time.Minute)
	if got := m.a11yTree().Say; !slices.Equal(got, []string{"The build failed."}) {
		t.Fatalf("first tree says %q", got)
	}
	if got := m.a11yTree().Say; len(got) != 0 {
		t.Fatalf("second tree says %q again", got)
	}
}

// TestA11yTreeNamesPaneState: the focused pane carries the focused state and
// its agent state word in its name. Negative control: drop the state word
// from a11yPaneName.
func TestA11yTreeNamesPaneState(t *testing.T) {
	w := newTestWindow(t, "probe-0001", 40, 10)
	w.CustomName = "build"
	w.AgentState = "working"
	m := newTestOS(w)
	tr := m.a11yTree()
	n, _, ok := tr.Find(tr.Focus)
	if !ok {
		t.Fatalf("the tree has no focus: %+v", tr)
	}
	if n.Role != a11y.RoleTerminal || n.Name != "build, working" || !n.States.Has(a11y.Focused) {
		t.Fatalf("focused node is %+v", n)
	}
}
