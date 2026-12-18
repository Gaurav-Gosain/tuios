package kit

import (
	"testing"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/motion"
	"tuios.dev/ui/token"
)

func TestSheetSlidesInAndCloses(t *testing.T) {
	f := testFrame(80, 20, token.TrueColor)
	f.Motion = motion.Full
	screen := cell.Rect{W: 80, H: 20}
	s := Sheet{Title: "Settings", Width: 30}
	t0 := f.Now
	s.Open(t0)
	f.Begin(t0.Add(motion.Fast / 3))
	s.Draw(f, screen, nil)
	mid := s.Rect().X
	f.Begin(t0.Add(time.Second))
	s.Draw(f, screen, nil)
	if end := s.Rect().X; end != 50 || mid <= end {
		t.Fatalf("panel x went %d then %d, want a slide to 50", mid, end)
	}
	if a := s.Update(ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: 60, Y: 5, Action: ui.Press, Button: ui.Left}}); a.Kind != ui.Handled {
		t.Fatalf("a press in the panel gave %v", a.Kind)
	}
	if a := s.Update(ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: 5, Y: 5, Action: ui.Press, Button: ui.Left}}); a.Kind != ui.Dismiss || s.IsOpen() {
		t.Fatalf("a press on the scrim gave %v, open %v", a.Kind, s.IsOpen())
	}
}
