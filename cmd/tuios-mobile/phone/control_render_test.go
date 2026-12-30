package phone

import (
	"image/color"
	"math"
	"testing"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

func TestRenderedControlContrast(t *testing.T) {
	linear := func(channel uint8) float64 {
		v := float64(channel) / 255
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	light := func(c color.RGBA) float64 {
		return 0.2126*linear(c.R) + 0.7152*linear(c.G) + 0.0722*linear(c.B) + 0.05
	}
	ratio := func(a, b color.RGBA) float64 {
		x, y := light(a), light(b)
		return max(x, y) / min(x, y)
	}
	for _, grey := range []bool{false, true} {
		for _, dark := range []bool{false, true} {
			tt := ui.NewTesterWith(func() {
				ui.Current().SetThemes(themeOf(grey, false), themeOf(grey, true))
				column(s.Width(200), s.Background(tone.Raised)).Children(func() {
					button("Start", lookMain, func() { t.Error("An unavailable action ran.") }).Disabled(true)
					switchFace(func() bool { return false })
					switchFace(func() bool { return true })
				})
			}, 200, 116, ui.TesterOptions{Dark: dark})
			tt.Advance(time.Second)
			img := tt.Image()
			fill := img.RGBAAt(20, 26)
			var label float64
			for y := 10; y < 42; y++ {
				for x := 60; x < 140; x++ {
					label = max(label, ratio(fill, img.RGBAAt(x, y)))
				}
			}
			info, ok := tt.AccessNamed("Start")
			if !ok || !info.Disabled || label < 4.5 {
				t.Errorf("gray %t, dark %t, disabled %t, label contrast %.2f", grey, dark, info.Disabled, label)
			}
			for i, x := range []int{16, 36} {
				y := 68 + i*32
				track := img.RGBAAt(52-x, y)
				thumb := ratio(track, img.RGBAAt(x, y))
				surface := ratio(track, img.RGBAAt(70, y))
				t.Logf("gray %t, dark %t, on %t, label %.2f, thumb %.2f, surface %.2f", grey, dark, i == 1, label, thumb, surface)
				if thumb < 3 || surface < 3 {
					t.Errorf("Switch contrast is below 3 to 1.")
				}
			}
			tt.Close()
		}
	}
}
