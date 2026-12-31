package kit

import (
	"testing"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/motion"
	"tuios.dev/ui/token"
)

func TestStepsLineFills(t *testing.T) {
	f := testFrame(40, 2, token.TrueColor)
	f.Motion = motion.Full
	s := Steps{Items: []string{"Plan", "Build", "Land"}}
	r := cell.Rect{W: 40, H: 2}
	s.Draw(f, r)
	if _, _, ok := f.Clock.End(); ok {
		t.Fatal("still steps asked for a frame")
	}
	s.At = 1
	now := f.Now
	f.Begin(now)
	s.Draw(f, r)
	if _, _, ok := f.Clock.End(); !ok {
		t.Fatal("a moving line asked for no frame")
	}
	f.Begin(now.Add(time.Second))
	s.Draw(f, r)
	if _, _, ok := f.Clock.End(); ok {
		t.Fatal("a full line still asked for a frame")
	}
}

func TestCompactStepsRespectWidth(t *testing.T) {
	f := testFrame(12, 1, token.TrueColor)
	f.Set(4, 0, 'X', 0)
	steps := Steps{ID: hit.Key("steps"), Items: []string{"Plan", "Build", "Land"}, At: 2}
	steps.Draw(f, cell.Rect{X: 2, W: 2, H: 1})
	if f.Buf.At(4, 0).Rune != 'X' {
		t.Error("A step covered the next control.")
	}
	if a := steps.Update(ui.Click(4, 0)); a.Used() {
		t.Error("The steps accepted a click on the next control.")
	}
	if a := steps.Update(ui.Click(2, 0)); a.Kind != ui.Select || a.Index != 0 {
		t.Error("The visible step did not accept a click.")
	}
}
