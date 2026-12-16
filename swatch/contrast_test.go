package swatch

import (
	"image/color"
	"math"
	"testing"
)

func TestLuminanceIsLinear(t *testing.T) {
	black, white := color.RGBA{A: 255}, color.RGBA{255, 255, 255, 255}
	if got := Contrast(black, white); math.Abs(got-21) > 1e-9 {
		t.Fatalf("black on white measures %v, want 21", got)
	}
	grey, _ := ParseHex("#808080")
	if got, want := Luminance(grey), Linearize(128.0/255); math.Abs(got-want) > 1e-12 {
		t.Fatalf("grey 128 has luminance %v, want the linear %v", got, want)
	}
}

// Light or dark is one answer: a ground is light when black text on it
// measures more contrast than white text, give or take the band around mid
// grey. Magenta was dark to the old gamma-space average.
func TestIsLightAgreesWithContrast(t *testing.T) {
	black, white := color.RGBA{A: 255}, color.RGBA{255, 255, 255, 255}
	for _, hex := range []string{"#ff00ff", "#000080", "#ffff00", "#1e1e2e", "#eff1f5", "#00a0ff", "#c0c000", "#ff0000"} {
		c, _ := ParseHex(hex)
		byContrast := Contrast(c, black) > Contrast(c, white)
		if IsLight(c) != byContrast && math.Abs(Luminance(c)-MidGrey) > 0.04 {
			t.Errorf("%s: IsLight %v, black text wins %v", hex, IsLight(c), byContrast)
		}
	}
	m, _ := ParseHex("#ff00ff")
	if !IsLight(m) {
		t.Error("magenta reads as dark")
	}
}

func TestOKLabRoundTrip(t *testing.T) {
	for _, hex := range []string{"#000000", "#ffffff", "#ff00ff", "#123456", "#808080"} {
		c, _ := ParseHex(hex)
		if got := ToOKLab(c).RGBA(); got != c {
			t.Errorf("%s came back as %v", hex, got)
		}
	}
	a, _ := ParseHex("#000000")
	b, _ := ParseHex("#ffffff")
	if Mix(a, b, 0) != a || Mix(a, b, 1) != b {
		t.Error("Mix at its ends is not its ends")
	}
}
