package app

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

func TestNudgeDuringSnap(t *testing.T) {
	w := &terminal.Window{ID: "pane", Workspace: 1, X: 42, Y: 6, Width: 40, Height: 14}
	m := &OS{Width: 160, Height: 50, CurrentWorkspace: 1, Windows: []*terminal.Window{w}}
	left := m.PaneLeft()
	m.addAnimation(m.newSnapAnimation(w, left, 6, 40, 14, time.Second))
	if !m.NudgeFocused(2, 0, 0, 0) {
		t.Fatal("The pane ignored the move.")
	}
	m.CompleteAllAnimations()
	if w.X != left+2 {
		t.Fatalf("The pane landed at %d. Expected %d.", w.X, left+2)
	}
}
