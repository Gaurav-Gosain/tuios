package phone_test

import (
	"image/color"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

func TestPhoneInkOnControls(t *testing.T) {
	for theme, k := range map[string]appui.Tokens{"dark": appui.Dark, "light": appui.Light, "gray dark": appui.Grey, "gray light": appui.GreyLight} {
		t.Run(theme, func(t *testing.T) {
			lowest := 100.0
			check := func(role string, ink, bg color.Color) {
				ratio := contrast(ink, bg)
				lowest = min(lowest, ratio)
				if ratio < 4.5 {
					t.Errorf("%s has contrast %.2f on %v", role, ratio, bg)
				}
			}
			check("primary", k.PrimFg, k.PrimBg)
			for _, base := range []color.Color{k.Ground, k.Pane, k.Sheet, k.Raised} {
				for _, bg := range []color.Color{base, over(k.Fill, base), over(k.Fill2, base), over(k.Well, base), over(k.Sel, base)} {
					for role, ink := range map[string]color.Color{"text": k.Text, "context": k.Text2, "time": k.Text3, "question": k.Need, "error": k.Err, "done": k.Ok, "selection": k.Accent, "work": k.Work} {
						check(role, ink, bg)
					}
				}
				check("selected label", k.Text, over(k.Sel, over(k.Fill, base)))
			}
			t.Logf("Lowest contrast %.2f", lowest)
		})
	}
}
