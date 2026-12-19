package kit

import (
	"testing"
	"time"

	"tuios.dev/ui"
	"tuios.dev/ui/motion"
	"tuios.dev/ui/token"
)

func TestAccordionGrowsAndClosesOthers(t *testing.T) {
	f := testFrame(30, 30, token.TrueColor)
	f.Motion = motion.Full
	a := Accordion{Items: []AccordionItem{{Title: "One", Body: "first body"}, {Title: "Two", Body: "second body"}}}
	a.Draw(f, f.Rect())
	if h := a.Height(30, f.Now); h != 4 {
		t.Fatalf("closed height %d, want 4", h)
	}
	a.Update(ui.Event{Kind: ui.KeyEvent, Key: "enter"})
	t0 := f.Now.Add(time.Millisecond)
	a.Height(30, t0)
	mid := a.Height(30, t0.Add(motion.Base/2))
	full := a.Height(30, t0.Add(time.Second))
	if full != 6 || mid <= 4 || mid >= full {
		t.Fatalf("heights while it opens: %d then %d, want between 4 and 6, then 6", mid, full)
	}
	f.Begin(t0.Add(time.Second))
	a.Draw(f, f.Rect())
	a.Update(ui.Event{Kind: ui.KeyEvent, Key: "down"})
	a.Update(ui.Event{Kind: ui.KeyEvent, Key: "enter"})
	if a.IsOpen(0) || !a.IsOpen(1) {
		t.Fatalf("after opening two: one %v, two %v", a.IsOpen(0), a.IsOpen(1))
	}
}
