package phone_test

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

// TestKeyboardLeavesTheButton: over the keyboard, a sheet and a dialog show the
// text box and its main button, on every size and with large text.
func TestKeyboardLeavesTheButton(t *testing.T) {
	windows := []struct {
		device
		keyboard float32
	}{
		{device{name: "phone", w: 402, h: 874}, 336},
		{device{name: "small", w: 360, h: 640}, 300},
		{device{name: "land", w: 874, h: 402}, 200},
		{device{name: "tablet", w: 1376, h: 1032}, 460},
		{device{name: "tall", w: 834, h: 1194}, 400},
	}
	texts := map[string]string{"short": "Fix the login", "long": strings.Repeat("Limit the login route to 5 tries a minute. ", 30)}
	for _, w := range windows {
		for _, scale := range []float32{1, 1.3, 1.8} {
			for name, text := range texts {
				t.Run(w.name+"/"+name, func(t *testing.T) {
					r := openNew(t, w.device)
					r.SetPreferences(ui.Preferences{TextScale: scale})
					r.shows("web")
					r.write(newField, text)
					r.SetInsets(24, 0, w.keyboard, 0)
					r.settle()
					r.over(w.h-w.keyboard, newField, "Start")
				})
			}
			t.Run(w.name+"/dialog", func(t *testing.T) {
				r := open(t, w.device)
				r.SetPreferences(ui.Preferences{TextScale: scale})
				r.a.AskName("New project", "Create", "", func(string) {})
				r.settle()
				r.SetInsets(24, 0, w.keyboard, 0)
				r.settle()
				r.over(w.h-w.keyboard, "Name", "Cancel", "Create")
			})
		}
	}
}

// over fails when one of names is not whole above line, or not on the screen.
func (r *rig) over(line float32, names ...string) {
	r.t.Helper()
	for _, name := range names {
		n, ok := r.AccessNamed(name)
		if !ok {
			r.t.Errorf("%q does not show", name)
			continue
		}
		if b := n.Bounds; b.Y < 24 || b.Y+b.H > line+0.5 || b.H < 40 {
			r.t.Errorf("%q is from %.0f to %.0f, and the keyboard is at %.0f", name, b.Y, b.Y+b.H, line)
		}
	}
}

func TestNewStaysAboveALandscapeKeyboard(t *testing.T) {
	d := device{"land", 874, 402, 0, 62, 21, 62}
	r := openNew(t, d)
	r.SetPreferences(ui.Preferences{TextScale: 1.5})
	r.shows("web")
	r.write(newField, "Fix the login")
	for _, bottom := range []float32{253, 21, 253} {
		r.SetInsets(d.top, d.right, bottom, d.left)
		r.settle()
		for _, name := range []string{"New agent", "Start", "Close"} {
			n, ok := r.AccessNamed(name)
			if b := n.Bounds; !ok || b.Y < d.top || b.Y+b.H > d.h-bottom {
				t.Errorf("%s has bounds %+v with %.0f points available", name, b, d.h-bottom)
			}
		}
	}
	r.tap("Agent: Claude")
	r.sees("9% left, full again on Friday")
}
