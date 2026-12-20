package theme

import (
	"image/color"
	"testing"

	"github.com/charmbracelet/colorprofile"
	tint "github.com/lrstanley/bubbletint/v2"
)

// TestHighContrastThemesReachSevenToOne: the two high contrast themes keep
// the pane text, every coloured ANSI slot, the chrome text and the accent at
// 7:1 or more, the WCAG AAA level, and the status inks at 4.5:1 on the
// chrome surface. Negative control: set the dark theme's blue to #3050A0.
func TestHighContrastThemesReachSevenToOne(t *testing.T) {
	prev := ColorProfile()
	SetColorProfile(colorprofile.TrueColor)
	t.Cleanup(func() {
		SetColorProfile(prev)
		_ = Initialize("")
	})
	EnsureRegistry()
	for _, id := range []string{"high_contrast_dark", "high_contrast_light"} {
		tn, ok := tint.GetTint(id)
		if !ok {
			t.Fatalf("%s is not registered", id)
		}
		bg := AsColor(tn.Bg)
		check := func(what string, c color.Color, on color.Color, floor float64) {
			t.Helper()
			if r := ContrastRatio(c, on); r < floor {
				t.Errorf("%s: %s measures %.2f:1, want %.1f:1", id, what, r, floor)
			}
		}
		check("pane text", AsColor(tn.Fg), bg, 7)
		slots := []*tint.Color{tn.Red, tn.Green, tn.Yellow, tn.Blue, tn.Purple, tn.Cyan,
			tn.BrightBlack, tn.BrightRed, tn.BrightGreen, tn.BrightYellow, tn.BrightBlue, tn.BrightPurple, tn.BrightCyan}
		for i, s := range slots {
			check("ANSI slot "+string(rune('a'+i)), AsColor(s), bg, 7)
		}
		if err := Initialize(id); err != nil {
			t.Fatal(err)
		}
		p := UI()
		check("chrome text", p.Fg, p.Surface, 7)
		check("dim chrome text", p.FgDim, p.Surface, 7)
		check("accent", p.Accent, p.Surface, 7)
		for name, ink := range map[string]color.Color{"warn": p.Warn, "success": p.Success, "info": p.Info, "warning": p.Warning} {
			if ink != nil {
				check(name, ink, p.Surface, 4.5)
			}
		}
	}
}
