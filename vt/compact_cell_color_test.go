package vt

import (
	"image/color"
	"testing"
)

type themeInk struct{ r, g, b uint8 }

func (c themeInk) RGBA() (r, g, b, a uint32) { return color.RGBA{c.r, c.g, c.b, 255}.RGBA() }

// TestThemeColorsStayApartInHalfBlocks: a QR code drawn with upper half blocks
// in two theme colours keeps the four kinds of cell apart. The first cell has
// one new colour as its text and its background.
func TestThemeColorsStayApartInHalfBlocks(t *testing.T) {
	light, dark := themeInk{192, 202, 245}, themeInk{21, 22, 30}
	var pal [16]color.Color
	for i := range pal {
		pal[i] = themeInk{uint8(i), 100, 100}
	}
	pal[0], pal[15] = dark, light
	e := NewEmulator(8, 2)
	e.SetThemeColors(light, dark, light, pal)
	if _, err := e.Write([]byte("\x1b[97;107m▀\x1b[97;40m▀\x1b[30;107m▀\x1b[30;40m▀")); err != nil {
		t.Fatal(err)
	}
	for x, want := range [][2]color.Color{{light, light}, {light, dark}, {dark, light}, {dark, dark}} {
		c := e.CellAt(x, 0)
		if c.Style.Fg != want[0] || c.Style.Bg != want[1] {
			t.Errorf("cell %d is %v on %v, want %v on %v", x, c.Style.Fg, c.Style.Bg, want[0], want[1])
		}
	}
}
