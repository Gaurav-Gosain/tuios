package loom

import (
	"image/color"
	"testing"

	"tuios.dev/cell"
	"tuios.dev/ui/token"
)

func TestThemePalette(t *testing.T) {
	th, err := token.Derive(token.Seeds{Ground: color.RGBA{0x1a, 0x1b, 0x26, 255}, Accent: color.RGBA{0xbb, 0x9a, 0xf7, 255}})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []token.Depth{token.TrueColor, token.Color256, token.Color16} {
		ft := th.Fit(d)
		p := ThemePalette(ft, false)
		if p.Theme() != ft {
			t.Fatalf("%v: Theme is not the fitted theme", d)
		}
		if got, want := p.cell("panel"), cell.Color(ft.Fill(token.Canvas, 0).Bg); got != want {
			t.Errorf("%v: panel is %x, want the canvas fill %x", d, got, want)
		}
		if got, want := p.cell("fg"), cell.Color(ft.Ink(token.Canvas, 0).Fg.Color); got != want {
			t.Errorf("%v: fg is %x, want the ink %x", d, got, want)
		}
		if got, want := p.cell("series2"), cell.Color(ft.Series(1)); got != want {
			t.Errorf("%v: series2 is %x, want series 1 %x", d, got, want)
		}
	}
	if ThemePalette(th.Fit(token.TrueColor), true).Depth != ASCII {
		t.Error("ascii does not give the ASCII depth")
	}
}

func TestDefaultPaletteHasTheme(t *testing.T) {
	for _, d := range Depths() {
		if DefaultPalette(d).Theme() == nil {
			t.Errorf("%v: no theme", d)
		}
	}
}
