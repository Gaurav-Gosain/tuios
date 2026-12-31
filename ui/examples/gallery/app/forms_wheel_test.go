package app

import (
	"testing"

	"tuios.dev/ui"
)

func TestFormsWheelOutsidePanels(t *testing.T) {
	d := newFormsDemo().(*formsDemo)
	f := ui.NewFrame(80, 19, Fitted(0, 0))
	f.Begin(ShotTime)
	d.Draw(f, f.Rect())
	f.End()
	if !d.scroll.Overflows() || !d.ring.at[len(d.ring.at)-1].Empty() {
		t.Fatal("the test needs a short view with the calendar outside it")
	}
	d.Update(ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{Action: ui.Wheel, Button: ui.WheelDown, X: 1, Y: 2}})
	if d.scroll.Offset == 0 {
		t.Fatal("the wheel in the left margin did not scroll Forms")
	}
}
