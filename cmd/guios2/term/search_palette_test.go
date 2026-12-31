package term

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
)

func TestFindUsesNeutralAndViolet(t *testing.T) {
	light, dark := theme.PalettesOf(theme.DefaultHue, theme.DefaultAccent)
	for _, id := range []string{"", "gruvbox_dark", "catppuccin_latte"} {
		for _, night := range []bool{false, true} {
			colors := themeOf(id, night)
			p := light
			if night {
				p = dark
			}
			if colors.Search != p.Text3 || colors.SearchText != p.Base || colors.SearchSelected != p.Accent || colors.SearchSelectedText != p.AccentInk {
				t.Fatalf("unexpected search colors for theme %q in dark mode %v", id, night)
			}
		}
	}
}
