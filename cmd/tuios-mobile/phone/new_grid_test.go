package phone_test

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

func TestNewChoiceColumns(t *testing.T) {
	r := openNew(t, aPhone)
	r.shows("web")
	r.shows("9%")
	open := r.box("Open Claude")
	for _, pair := range [][2]string{{"Claude, ", "Codex, "}, {"Antigravity", "Gemini, "}, {"web, devbox", "tuios, "}, {"infra, ", "Another folder"}} {
		l, rr := r.starts(pair[0]).Bounds, r.starts(pair[1]).Bounds
		if l.W != rr.W || l.Y != rr.Y || l.H < 44 || rr.H < 44 || l.X != 20 || rr.X+rr.W != aPhone.w-20 || rr.X-l.X-l.W != 8 || l.Y+l.H > open.Y {
			t.Errorf("%v at %v and %v, primary action at %v", pair, l, rr, open)
		}
	}
	r.SetPreferences(ui.Preferences{TextScale: 2})
	r.settle()
	open = r.box("Open Claude")
	location := r.starts("devbox · ~/src/web").Bounds
	if location.H <= 0 || location.Y+location.H > open.Y || open.H < 44 || open.Y+open.H > aPhone.h-aPhone.bottom {
		t.Fatalf("At double text size the destination is at %v and the button at %v", location, open)
	}
}

func TestNewWideChoiceColumns(t *testing.T) {
	for _, scale := range []float32{1.3, 1.8, 2} {
		r := openNew(t, aTablet)
		r.SetPreferences(ui.Preferences{TextScale: scale})
		r.settle()
		left := r.starts("infra, ").Bounds
		right := r.starts("Another folder").Bounds
		if left.Y != right.Y || right.H < 44 || right.X-left.X-left.W < 7.9 {
			t.Fatalf("At %g, folder choices are at %v and %v", scale, left, right)
		}
		if err := r.Click("Another folder"); err != nil {
			t.Fatal(err)
		}
		r.settle()
		r.shows("All folders on devbox")
	}
}
