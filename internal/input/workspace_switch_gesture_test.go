package input

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

// TestWorkspaceSwitchEndsAPaneDrag is the FuzzModel stuck-gesture finding: a
// press on a pane, a switch to an empty workspace while the button is held,
// then a motion and the release. The pane was still marked as manipulated
// after the release, so it stopped drawing new output.
func TestWorkspaceSwitchEndsAPaneDrag(t *testing.T) {
	o, wa, wb := twoPaneBSP(t)
	left, _ := leftPaneOf(wa, wb)
	slotX, slotY, slotW, slotH := left.X, left.Y, left.Width, left.Height
	cx, cy := contentCell(left)

	handleMouseClick(clickMsg(cx, cy), o)
	if o.LiveWindowDrag() != left {
		t.Fatal("the press did not grab the pane")
	}
	o.SwitchToWorkspace(2)
	handleMouseMotion(tea.MouseMotionMsg{Button: tea.MouseLeft, X: 0, Y: 0}, o)
	handleMouseRelease(tea.MouseReleaseMsg{Button: tea.MouseLeft, X: 0, Y: 0}, o)

	if o.Dragging || o.InteractionMode {
		t.Errorf("drag outlived the release: Dragging=%v InteractionMode=%v", o.Dragging, o.InteractionMode)
	}
	assertGestureEnded(t, o, left)
	if left.X != slotX || left.Y != slotY || left.Width != slotW || left.Height != slotH {
		t.Errorf("pane at %d,%d %dx%d, want its slot %d,%d %dx%d",
			left.X, left.Y, left.Width, left.Height, slotX, slotY, slotW, slotH)
	}
}
