package token

import (
	"image/color"
	"testing"
)

func ansiOf(hex ...string) []color.Color {
	out := make([]color.Color, len(hex))
	for i, h := range hex {
		out[i] = Hex(h)
	}
	return out
}

// TestSeriesDistinct holds every chart series to its own colour, at every
// depth, for a dark and a light theme and for each ANSI accent slot.
func TestSeriesDistinct(t *testing.T) {
	for _, s := range []Seeds{
		{Ground: Hex("#000000"), Ink: Hex("#fffaf1"), Accent: Hex("#6b50ff"), ANSI: ansiOf(
			"#000000", "#ff388b", "#00d787", "#ff985a", "#00a4ff", "#6b50ff", "#00d7d7", "#c8c8c8",
			"#6c6c6c", "#ff5fa0", "#00ffb2", "#ffb07f", "#5fc4ff", "#8f7bff", "#5fffff", "#fffaf1")},
		{Ground: Hex("#eff1f5"), Ink: Hex("#4c4f69"), Accent: Hex("#1e66f5")},
		{Ground: Hex("#1a1b26"), Ink: Hex("#c0caf5"), Accent: Hex("#bb9af7")},
		{Ground: Hex("#1e1e2e"), Ink: Hex("#cdd6f4"), Accent: Hex("#a6e3a1")},
	} {
		th := MustDerive(s)
		for _, d := range []Depth{TrueColor, Color256, Color16} {
			f := th.Fit(d)
			for i := range 6 {
				for j := i + 1; j < 6; j++ {
					a, b := f.Series(i), f.Series(j)
					if a == b || d == Color16 && a.Index()&7 == b.Index()&7 {
						t.Errorf("%v accent %v: series %d and %d are %v and %v", d, s.Accent, i, j, a, b)
					}
				}
			}
		}
	}
}
