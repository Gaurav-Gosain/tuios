package phone_test

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
)

// TestTrayFitsANarrowWindow: every action of the tray is whole on the
// smallest phone, at every text size.
func TestTrayFitsANarrowWindow(t *testing.T) {
	for _, w := range []float32{320, 360, 402} {
		for _, scale := range []float32{1, 1.3, 1.8} {
			r := openPane(t, device{"narrow", w, 640, 24, 0, 16, 0}, "w1")
			r.SetPreferences(ui.Preferences{TextScale: scale})
			r.pass(time.Second)
			for _, c := range []struct {
				open  string
				tiles []string
			}{
				{"Actions", []string{"Split right", "Next pane", "Prefix"}},
				{"Prefix", []string{"Split right", "Next pane", "Close pane"}},
			} {
				r.press(c.open)
				r.pass(time.Second)
				for _, name := range c.tiles {
					if b := r.box(name); b.X < 16 || b.X+b.W > w-16 {
						t.Errorf("%v wide, text at %v: %s of %s is at %v", w, scale, name, c.open, b)
					}
				}
			}
		}
	}
}

// TestUnsentFitsANarrowWindow: the answers for unsent text are whole. Where the
// two buttons have no room, one row opens a menu with both.
func TestUnsentFitsANarrowWindow(t *testing.T) {
	const words = "Some of your typing possibly did not reach the pane."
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
			r.press("Some of your typing possibly did not reach the pane.")
			r.pass(time.Second)
			r.press(answer)
			r.pass(time.Second)
			if r.b.PaneLate != 0 {
				t.Errorf("text at %v: %d bytes wait after %s", scale, r.b.PaneLate, answer)
			}
		}
	}
}
