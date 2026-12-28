package phone_test

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
)

// TestTheBarAndItsMenusAreWhole: on each phone and at each text size, the keys,
// the tray and the pages of the pane menu show every button whole, with its
// label on one line inside it, and all of the actions can be reached.
func TestTheBarAndItsMenusAreWhole(t *testing.T) {
	actions := []string{"New pane", "Split right", "Split down", "Next pane", "Enlarge", "Paste", "Find", "Prefix"}
	for _, size := range [][2]float32{{320, 568}, {320, 693}, {393, 852}, {430, 932}, {852, 393}} {
		for _, scale := range []float32{1, 1.3, 1.8} {
			d := device{"narrow", size[0], size[1], 24, 0, 16, 0}
			seen, stop := phonetest.WatchLabels()
			seen.Edge = 2
			r := openPane(t, d, "w1")
			r.SetPreferences(ui.Preferences{TextScale: scale})
			r.pass(time.Second)
			whole := func(where string, in float32) {
				t.Helper()
				for _, fault := range seen.Faults(r.Tester, ui.Size{Width: d.w, Height: d.h}, ui.Insets{Top: d.top, Bottom: in}, scale) {
					t.Errorf("%v, text at %v, %s: %s", size, scale, where, fault)
				}
			}
			for _, low := range []float32{d.bottom, 291} {
				if low > d.h/2 {
					low = d.h / 2
				}
				r.SetInsets(d.top, d.right, low, d.left)
				r.pass(time.Second)
				whole("the keys", low)
				r.press("Actions")
				r.pass(time.Second)
				whole("the tray", low)
				if _, all := r.AccessNamed("Prefix"); !all {
					r.press("More actions")
					r.pass(time.Second)
					whole("the sheet", low)
				}
				for _, name := range actions {
					if _, ok := r.AccessNamed(name); !ok {
						t.Errorf("%v, text at %v: no %s", size, scale, name)
					}
				}
				if r.named("Close") {
					r.press("Close")
				} else {
					r.back()
				}
				r.pass(time.Second)
			}
			stop()
		}
	}
}

// TestUnsentFitsANarrowWindow: the answers for unsent text are whole. Where the
// two buttons have no room, one row opens a menu with both.
func TestUnsentFitsANarrowWindow(t *testing.T) {
	const words = "Your typing waits for you. Check the pane before you send."
	for _, w := range []float32{320, 360, 402} {
		for _, scale := range []float32{1, 1.3, 1.8} {
			for _, answer := range []string{"Send now", "Discard"} {
				r := openPane(t, device{"narrow", w, 640, 24, 0, 16, 0}, "w1", func(b *phonetest.Backend) { b.PaneLate = 4 })
				r.SetPreferences(ui.Preferences{TextScale: scale})
				r.pass(time.Second)
				if _, ok := r.AccessNamed(answer); !ok {
					r.press(words)
					r.pass(time.Second)
				}
				if b := r.box(answer); b.X < 12 || b.X+b.W > w-12 {
					t.Errorf("%v wide, text at %v: %s is at %v", w, scale, answer, b)
				}
				r.press(answer)
				r.pass(time.Second)
				if r.b.PaneLate != 0 {
					t.Errorf("%v wide, text at %v: %d bytes wait after %s", w, scale, r.b.PaneLate, answer)
				}
			}
		}
	}
}

// TestUnsentLeavesRoomForThePane: with two panes side by side on a low window,
// unsent text takes one row, and its menu has both answers.
func TestUnsentLeavesRoomForThePane(t *testing.T) {
	for _, answer := range []string{"Send now", "Discard"} {
		for _, scale := range []float32{1, 1.3} {
			r := openPane(t, device{"side", 874, 402, 24, 0, 16, 0}, "w1", func(b *phonetest.Backend) { b.PaneLate = 4 })
			r.SetPreferences(ui.Preferences{TextScale: scale})
			r.pass(time.Second)
			if pane := r.box("Terminal auth-refresh"); pane.H < 54 {
				t.Errorf("text at %v: the pane is at %v", scale, pane)
			}
			r.press("Your typing waits for you. Check the pane before you send.")
			r.pass(time.Second)
			r.press(answer)
			r.pass(time.Second)
			if r.b.PaneLate != 0 {
				t.Errorf("text at %v: %d bytes wait after %s", scale, r.b.PaneLate, answer)
			}
		}
	}
}
