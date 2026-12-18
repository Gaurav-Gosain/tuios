package kit

import (
	"testing"
	"time"

	"tuios.dev/cell"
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
