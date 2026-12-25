package input

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/layout"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

// TestAKeyDuringASelectionLeavesThePaneWhereItIs holds the button down in a
// pane, presses a key and releases. The press starts a selection and the key
// ends it, so the release has nothing to drop. It used to run as the end of a
// pane drag: a tiled pane went to the slot of the last drag, or to a size of
// zero when there was none, and a floating pane snapped to the edge under the
// pointer.
func TestAKeyDuringASelectionLeavesThePaneWhereItIs(t *testing.T) {
	motion := config.Global.Motion
	config.Global.Motion = config.MotionNone
	t.Cleanup(func() { config.Global.Motion = motion })
	for _, tc := range []struct {
		name      string
		tiled     bool
		dx        int
		priorDrag bool
	}{
		{"tiled, a click", true, 0, false},
		{"tiled, a drag to the other pane", true, 60, false},
		{"floating, a drag to the edge", false, 89, false},
		{"tiled after an earlier drag", true, 60, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o, wa, wb := twoPaneBSP(t)
			left, right := leftPaneOf(wa, wb)
			o.AutoTiling = tc.tiled
			if tc.priorDrag {
				x, y := contentCell(right)
				handleMouseClick(ctrlClickMsg(x, y), o)
				handleMouseMotion(ctrlMotionMsg(x+10, y), o)
				if o.LiveWindowDrag() != right {
					t.Fatal("the first drag did not start")
				}
				handleMouseRelease(ctrlReleaseMsg(x+10, y), o)
			}
			o.FocusedWindow = indexOf(o, left)
			o.Mode = app.TerminalMode
			rect := func(w *terminal.Window) layout.Rect {
				return layout.Rect{X: w.X, Y: w.Y, W: w.Width, H: w.Height}
			}
			want := rect(left)
			x, y := contentCell(left)

			handleMouseClick(tea.MouseClickMsg{Button: tea.MouseLeft, X: x, Y: y}, o)
			if !left.InCopyMode() {
				t.Fatal("the press did not start a selection")
			}
			HandleTerminalModeKey(tea.KeyPressMsg{Code: tea.KeyEscape}, o)
			if left.InCopyMode() {
				t.Fatal("the key did not end the selection")
			}
			if tc.dx != 0 {
				handleMouseMotion(tea.MouseMotionMsg{Button: tea.MouseLeft, X: x + 10, Y: y + 2}, o)
				if got := rect(left); got != want {
					t.Errorf("the pane moved to %+v before release, want %+v", got, want)
				}
			}
			handleMouseRelease(tea.MouseReleaseMsg{Button: tea.MouseLeft, X: x + tc.dx, Y: y}, o)

			if got := rect(left); got != want {
				t.Errorf("the pane is at %+v after the release, want %+v", got, want)
			}
			if o.Dragging || o.InteractionMode {
				t.Errorf("the gesture outlived the button: Dragging=%v InteractionMode=%v", o.Dragging, o.InteractionMode)
			}
		})
	}
}
