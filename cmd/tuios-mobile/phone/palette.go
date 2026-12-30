package phone

import (
	"image/color"

	s "github.com/Gaurav-Gosain/mygo/v2/style"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

// TermPalette is the terminal's colours for the dark or the light look: the theme's ANSI
// colours (Tokyo Night on dark, a matched light set on light) on the
// chrome's pane colour, as design v2 has it: the theme lives in the
// terminal content, the chrome stays neutral.
func TermPalette(dark bool) termview.Palette {
	var p termview.Palette
	if dark {
		ansi, _, _, _, ok := theme.Colors("tokyonight")
		if ok {
			p.ANSI = ansi
			p.ANSI[8] = hex(0x6b6c80)
		}
		p.Fg = appui.Dark.Text
	} else {
		p.ANSI = lightANSI()
		p.Fg = appui.Light.Text
	}
	p.Bg = appui.Light.Pane
	if dark {
		p.Bg = appui.Dark.Pane
	}
	p.Cursor = p.Fg
	return p
}

func panePalette(dark bool, pane s.Color) termview.Palette {
	pal := TermPalette(dark)
	pal.Bg = color.NRGBA{R: pane.R, G: pane.G, B: pane.B, A: 255}
	return pal
}

func hex(v uint32) color.NRGBA {
	return color.NRGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 0xff}
}

func lightANSI() [16]color.Color {
	return [16]color.Color{
		hex(0x2b2d36), hex(0xc43d55), hex(0x3d7a1f), hex(0x8f5e15), hex(0x2e5fd0), hex(0x7c4fd6), hex(0x0f718f), hex(0x5d5e66),
		hex(0x7c7d8c), hex(0xc43d55), hex(0x3d7a1f), hex(0x8f5e15), hex(0x2e5fd0), hex(0x7c4fd6), hex(0x0f718f), hex(0x111113),
	}
}
