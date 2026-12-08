package roles

import (
	"image/color"
	"math"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

// Color is an sRGB colour with straight alpha, as MyGo's ui.Color without
// its wide gamut part. Mix, Over and Alpha do what MyGo's do.
type Color struct{ R, G, B, A uint8 }

// RGB returns an opaque colour.
func RGB(r, g, b uint8) Color { return Color{r, g, b, 255} }

// RGBA returns a colour with alpha between 0 and 1.
func RGBA(r, g, b uint8, alpha float32) Color { return Color{r, g, b, alphaByte(alpha)} }

// Hex parses "#rrggbb". It panics on other input, which is a mistake in
// the program.
func Hex(s string) Color {
	v, err := strconv.ParseUint(strings.TrimPrefix(s, "#"), 16, 32)
	if err != nil || len(s) != 7 {
		panic("roles: invalid colour " + s)
	}
	return RGB(uint8(v>>16), uint8(v>>8), uint8(v))
}

func alphaByte(a float32) uint8 {
	if a <= 0 {
		return 0
	}
	if a >= 1 {
		return 255
	}
	return uint8(a*255 + 0.5)
}

// Alpha returns the colour with its alpha multiplied by a.
func (c Color) Alpha(a float32) Color {
	c.A = alphaByte(float32(c.A) / 255 * a)
	return c
}

// Mix returns the colour t of the way from c to o.
func (c Color) Mix(o Color, t float32) Color {
	t = max(0, min(t, 1))
	m := func(a, b uint8) uint8 { return uint8(float32(a)*(1-t) + float32(b)*t + 0.5) }
	return Color{m(c.R, o.R), m(c.G, o.G), m(c.B, o.B), m(c.A, o.A)}
}

// Over returns c composited over the opaque colour base.
func (c Color) Over(base Color) Color {
	o := c.Mix(base, 1-float32(c.A)/255)
	o.A = base.A
	return o
}

// Oklch returns the colour of CSS's oklch(l c h), as MyGo's ui.Oklch
// shows it on a window that draws sRGB: mapped into Display P3, and a
// colour P3 holds but sRGB does not mapped to the nearest sRGB colour.
func Oklch(l, c, h float32) Color {
	r, g, b := gamutMap(displayP3, float64(l), float64(c), float64(h))
	r, g, b = linearP3ToSRGB(r, g, b)
	er, eg, eb := encode(r), encode(g), encode(b)
	q := func(v float64) float64 { return math.Round(v*8192) / 8192 }
	er, eg, eb = q(er), q(eg), q(eb)
	const eps = 1.0 / 512
	in := func(v float64) bool { return v >= -eps && v <= 1+eps }
	if in(er) && in(eg) && in(eb) {
		byteOf := func(v float64) uint8 { return uint8(float32(max(0, min(v, 1)))*255 + 0.5) }
		return RGB(byteOf(er), byteOf(eg), byteOf(eb))
	}
	ll, cc, hh := oklchOf(oklab(decode(er), decode(eg), decode(eb)))
	lr, lg, lb := gamutMap(srgb, ll, cc, hh)
	byteOf := func(v float64) uint8 { return uint8(encode(v)*255 + 0.5) }
	return RGB(byteOf(lr), byteOf(lg), byteOf(lb))
}

// Term is a terminal theme: what a pane is painted with, and what the
// roles derive from. Its fields are named as MyGo's terminal.Theme's.
type Term struct {
	Foreground, Background, Cursor, CursorText, Selection, SelectionText Color
	Palette                                                              [16]Color
}

// FromTheme is a tuios theme as a terminal theme, false for none or one
// with no foreground or background.
func FromTheme(id string) (*Term, bool) {
	if id == "" {
		return nil, false
	}
	theme.EnsureRegistry()
	pal, fg, bg, cursor, ok := theme.Colors(id)
	if !ok || fg == nil || bg == nil {
		return nil, false
	}
	th := &Term{Foreground: fromColor(fg), Background: fromColor(bg)}
	for i, c := range pal {
		if c != nil {
			th.Palette[i] = fromColor(c)
		}
	}
	th.Cursor = th.Foreground
	if cursor != nil {
		th.Cursor = fromColor(cursor)
	}
	th.CursorText = th.Background
	th.Selection = th.Palette[4].Mix(th.Background, 0.6)
	th.SelectionText = th.Foreground
	return th, true
}

func fromColor(c color.Color) Color {
	r, g, b, _ := c.RGBA()
	return RGB(uint8(r>>8), uint8(g>>8), uint8(b>>8))
}

// Look is the roles of a terminal theme on design v2, with its accent and
// the window's ground. Only the pane keeps the theme's colours: the chrome
// takes the theme background's hue at a chroma of at most
// appui.MaxChromeChroma.
func Look(th *Term) (p *Palette, accent, ground Color) {
	p = V2(th.Background, th.Foreground)
	return p, p.Accent, V2Ground(th.Background)
}

// Tilly is guios's own look, light or dark, where tuios names no theme:
// design v2's tokens for the chrome and the pane, and Tilly's own colours
// for the terminal palette.
func Tilly(dark bool) (th *Term, p *Palette, ground Color) {
	t := appui.Light
	ansi := tillyLightANSI
	if dark {
		t, ansi = appui.Dark, tillyDarkANSI
	}
	pane, text, accent := stdColor(t.Pane), stdColor(t.Text), stdColor(t.Accent)
	th = &Term{Foreground: text, Background: pane, Cursor: accent, CursorText: pane, SelectionText: text}
	for i, h := range ansi {
		th.Palette[i] = Hex(h)
	}
	th.Selection = accent.Mix(pane, 0.7)
	p = fromTokens(t, pane, text)
	return th, p, stdColor(t.Ground)
}

func stdColor(x color.Color) Color {
	n := color.NRGBAModel.Convert(x).(color.NRGBA)
	return Color{n.R, n.G, n.B, n.A}
}

var tillyDarkANSI = [16]string{"#45475a", "#f38ba8", "#a6e3a1", "#f9e2af", "#89b4fa", "#cba6f7", "#94e2d5", "#bac2de",
	"#585b70", "#f38ba8", "#a6e3a1", "#f9e2af", "#89b4fa", "#cba6f7", "#94e2d5", "#a6adc8"}

var tillyLightANSI = [16]string{"#5c5f77", "#d20f39", "#40a02b", "#c27b0f", "#1e66f5", "#8839ef", "#179299", "#acb0be",
	"#6c6f85", "#d20f39", "#40a02b", "#c27b0f", "#1e66f5", "#8839ef", "#179299", "#bcc0cc"}
