package app

import (
	"testing"

	"tuios.dev/ui"
)

func TestNumberFieldFocus(t *testing.T) {
	d := newFormsDemo().(*formsDemo)
	d.ring.set(3)
	d.Update(ui.Key("7"))
	d.Update(ui.Key("tab"))
	if d.count.Value != 7 || !d.delay.Focused {
		t.Fatalf("after Tab, count %g, delay focus %v", d.count.Value, d.delay.Focused)
	}
	d.Update(ui.Key("tab"))
	f := ui.NewFrame(140, 64, Fitted(0, 0))
	f.Begin(ShotTime)
	d.Draw(f, f.Rect())
	f.End()
	r := d.delay.Rect()
	if r.Empty() {
		t.Fatal("the delay field is missing")
	}
	d.Update(ui.Click(r.X+r.W-3, r.Y))
	d.Update(ui.Key("up"))
	if d.delay.Value != 1.75 || d.count.Value != 7 {
		t.Fatalf("after click and Up, count %g, delay %g", d.count.Value, d.delay.Value)
	}
}
