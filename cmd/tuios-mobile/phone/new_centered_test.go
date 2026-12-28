package phone_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

func TestNewDialogDragThreshold(t *testing.T) {
	for _, first := range []float32{0, 1, 2, 3, 4} {
		t.Run(fmt.Sprint(first), func(t *testing.T) {
			r := theBoard(t, aTablet)
			const title = "Add a dark mode to the settings page"
			r.in("To do", title)
			r.tap("Start an agent: " + title)
			r.shows("62% left. Full again at 18:00.")
			r.tap(newField)
			r.SetInsets(aTablet.top, 0, 336, 0)
			r.Key(ui.Cmd, ui.KeyA)
			r.Type("Edited task")
			r.SetInsets(aTablet.top, 0, aTablet.bottom, 0)
			r.settle()
			if field, ok := r.AccessNamed(newField); !ok || field.Value != "Edited task" {
				t.Fatal("The field did not show the edit before the drag.")
			}
			panel := r.starts("New agent").UnclippedBounds
			p := ui.Point{X: panel.X + 74, Y: panel.Y + 6}
			r.FingerDown(p)
			r.Advance(120 * time.Millisecond)
			r.FingerMove(ui.Point{X: p.X, Y: p.Y + first})
			p.Y += 18
			r.FingerMove(p)
			r.FingerUp(p)
			r.settle()
			field, open := r.AccessNamed(newField)
			if open != (first < 3) || open && field.Value != "Edited task" {
				t.Errorf("After the drag, open=%t and text=%q", open, field.Value)
			}
			if r.did("start-agent") || r.did("queue") {
				t.Error("The drag sent work.")
			}
		})
	}
}
