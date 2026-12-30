package phone_test

import (
	"image"
	"math"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
)

func iconSimilarity(a, b *image.RGBA, rect image.Rectangle) float64 {
	contrast := func(img *image.RGBA, x, y int) float64 {
		return float64(img.RGBAAt(x, y).G) - float64(img.RGBAAt(rect.Min.X, rect.Min.Y).G)
	}
	var dot, aa, bb float64
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			u, v := contrast(a, x, y), contrast(b, x, y)
			dot += u * v
			aa += u * u
			bb += v * v
		}
	}
	if aa == 0 || bb == 0 {
		return 0
	}
	return dot / math.Sqrt(aa*bb)
}

// TestSheetIcons compares the pane icons before, during and after the dialog, allowing for the dim background.
func TestSheetIcons(t *testing.T) {
	for _, look := range []string{"light", "dark"} {
		t.Run(look, func(t *testing.T) {
			d := aTablet
			b := phonetest.New()
			plainPanes(b)
			set := onlyTerminals()
			set.Commands = []string{"go test ./internal/auth/...", "git status --short"}
			a := phone.New(b, phone.Hooks{Files: phonetest.NewFiles()}, set)
			a.Now = func() time.Time { return phonetest.Now }
			tt := ui.NewTesterWith(a.View, d.w, d.h, ui.TesterOptions{Dark: look == "dark"})
			t.Cleanup(tt.Close)
			tt.SetInsets(d.top, d.right, d.bottom, d.left)
			r := &rig{Tester: tt, t: t, a: a, b: b}
			r.settle()
			a.SetTab(phone.TabTerminal)
			r.until("terminal", func() bool { return r.onScreen("Terminal build") })
			r.settle()
			before := r.Image()
			check := func(when string) {
				after := r.Image()
				for _, x := range []int{196, 709, 755, 801, 932, 1248, 1294, 1340} {
					if sim := iconSimilarity(before, after, image.Rect(x-10, 103, x+11, 124)); sim < 0.995 {
						t.Errorf("%s icon at x=%d similarity %.4f", when, x, sim)
					}
				}
			}
			r.tap("Saved commands")
			r.shows("Insert")
			check("open")
			r.tap("Close")
			check("closed")
		})
	}
}
