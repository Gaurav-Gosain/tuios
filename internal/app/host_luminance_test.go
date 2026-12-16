package app

import (
	"image/color"
	"math"
	"testing"
)

// The host probe measures the ground in linear light, as the palette rules
// do. Greys keep their old cut points. Magenta, dark to the old gamma-space
// average, now reads as light, as its contrast with black text says.
func TestHostLuminanceIsLinear(t *testing.T) {
	grey := func(v uint8) color.Color { return color.RGBA{v, v, v, 255} }
	if math.Abs(hostLuminance(grey(140))-hostLightAbove) > 1e-9 || math.Abs(hostLuminance(grey(110))-hostDarkBelow) > 1e-9 {
		t.Fatal("the grey cut points moved")
	}
	if hostLuminance(color.RGBA{255, 0, 255, 255}) <= hostLightAbove {
		t.Fatal("a magenta ground does not read as light")
	}
}
