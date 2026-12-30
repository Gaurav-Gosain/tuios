// Package theme is the Dusk look of guios: four surface levels with a
// violet-navy tint, one violet accent, and a state colour per fact. Its
// tokens follow the window's appearance and a hue: the chrome takes the hue
// of the tuios theme's background (285 by default) and keeps its chroma, so
// any terminal theme gets chrome of its own colour.
//
// The ui.Theme of a window holds the tokens that the widgets of MyGo read
// (Palette). The others are functions for style attributes, as
// s.Background(theme.Pane), which follow the hue: a change of the hue runs
// their bindings and rebuilds nothing.
package theme

import (
	"math"
	"sync"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

// DefaultHue is the chrome hue with no tuios theme.
const DefaultHue = 285

// Palette is one appearance of the tokens.
type Palette struct {
	// Base is the window frame, the sidebar and the stage behind the
	// panes; Pane the terminal panes and panels; Raised dialogs, the
	// decision bar and popovers; Well inputs and wells inside those.
	Base, Pane, Raised, Well s.Color
	// Fill and Fill2 are key caps and secondary buttons; Sel a selected
	// row; Line and Line2 hairlines and the focused pane's ring.
	Fill, Fill2, Sel, Line, Line2 s.Color
	// Text is names, Text2 descriptions, Text3 meta, Text4 counts only.
	Text, Text2, Text3, Text4 s.Color
	// Accent marks the primary button, focus, toggles and Working;
	// AccentInk is text on it.
	Accent, AccentInk, AccentSoft, AccentText, FocusLine, AccentLine s.Color
	// Need is "needs you", Work working, Err failed, Ok done or connected.
	Need, NeedSoft, Work, Err, ErrSoft, Ok, OkSoft s.Color
	Scrim                                          s.Color
}

type tok struct {
	l, c, h, a float32
	chrome     bool
	accent     bool
}

func chrome(l, c, a float32) tok   { return tok{l: l, c: c, a: a, chrome: true} }
func fixed(l, c, h, a float32) tok { return tok{l: l, c: c, h: h, a: a} }

func tint(l, c, dh, a float32) tok { return tok{l: l, c: c, h: dh, a: a, accent: true} }

type spec struct {
	base, pane, raised, well, fill, fill2, sel, line, line2,
	text, text2, text3, text4, accent, accentInk, accentSoft, accentText, focusLine, accentLine,
	need, needSoft, work, err, errSoft, ok, okSoft, scrim tok
}

var darkSpec = spec{
	base: chrome(0.18, 0.019, 1), pane: chrome(0.218, 0.024, 1), raised: chrome(0.258, 0.026, 1), well: chrome(0.198, 0.022, 1),
	fill: fixed(1, 0, 0, 0.06), fill2: fixed(1, 0, 0, 0.10), sel: fixed(1, 0, 0, 0.075), line: fixed(1, 0, 0, 0.075), line2: fixed(1, 0, 0, 0.13),
	text: chrome(0.95, 0.006, 1), text2: chrome(0.77, 0.018, 1), text3: chrome(0.63, 0.022, 1), text4: chrome(0.46, 0.022, 1),
	accent: tint(0.76, 0.12, 0, 1), accentInk: tint(0.2, 0.04, -4, 1), accentSoft: tint(0.76, 0.12, 0, 0.14), accentText: tint(0.82, 0.1, 0, 1),
	focusLine: tint(0.76, 0.12, 0, 0.72), accentLine: tint(0.76, 0.12, 0, 0.50),
	need: fixed(0.8, 0.115, 58, 1), needSoft: fixed(0.8, 0.115, 58, 0.14), work: tint(0.76, 0.12, 0, 1),
	err: fixed(0.7, 0.16, 18, 1), errSoft: fixed(0.7, 0.16, 18, 0.14), ok: fixed(0.8, 0.13, 152, 1), okSoft: fixed(0.8, 0.13, 152, 0.14),
	scrim: chrome(0.1, 0.02, 0.55),
}

var lightSpec = spec{
	base: chrome(0.965, 0.006, 1), pane: fixed(1, 0, 0, 1), raised: fixed(1, 0, 0, 1), well: chrome(0.975, 0.005, 1),
	fill: chrome(0.25, 0.03, 0.05), fill2: chrome(0.25, 0.03, 0.08), sel: fixed(1, 0, 0, 1), line: chrome(0.25, 0.03, 0.09), line2: chrome(0.25, 0.03, 0.15),
	text: chrome(0.22, 0.02, 1), text2: chrome(0.45, 0.02, 1), text3: chrome(0.54, 0.018, 1), text4: chrome(0.7, 0.015, 1),
	accent: tint(0.56, 0.17, -4, 1), accentInk: fixed(1, 0, 0, 1), accentSoft: tint(0.56, 0.17, -4, 0.10), accentText: tint(0.5, 0.17, -4, 1),
	focusLine: tint(0.56, 0.17, -4, 0.80), accentLine: tint(0.56, 0.17, -4, 0.45),
	need: fixed(0.58, 0.14, 50, 1), needSoft: fixed(0.7, 0.14, 52, 0.14), work: tint(0.56, 0.17, -4, 1),
	err: fixed(0.58, 0.19, 22, 1), errSoft: fixed(0.58, 0.19, 22, 0.12), ok: fixed(0.6, 0.13, 152, 1), okSoft: fixed(0.6, 0.13, 152, 0.12),
	scrim: chrome(0.3, 0.03, 0.22),
}

func (t tok) color(hue, accent float32) s.Color {
	h := t.h
	switch {
	case t.chrome:
		h = hue
	case t.accent:
		h = accent + t.h
	}
	c := s.Oklch(t.l, t.c, h).SRGB()
	if t.a < 1 {
		c = c.Alpha(t.a)
	}
	return c
}

func (sp *spec) palette(hue, accent float32) Palette {
	return Palette{
		Base: sp.base.color(hue, accent), Pane: sp.pane.color(hue, accent), Raised: sp.raised.color(hue, accent), Well: sp.well.color(hue, accent),
		Fill: sp.fill.color(hue, accent), Fill2: sp.fill2.color(hue, accent), Sel: sp.sel.color(hue, accent), Line: sp.line.color(hue, accent), Line2: sp.line2.color(hue, accent),
		Text: sp.text.color(hue, accent), Text2: sp.text2.color(hue, accent), Text3: sp.text3.color(hue, accent), Text4: sp.text4.color(hue, accent),
		Accent: sp.accent.color(hue, accent), AccentInk: sp.accentInk.color(hue, accent), AccentSoft: sp.accentSoft.color(hue, accent), AccentText: sp.accentText.color(hue, accent),
		FocusLine: sp.focusLine.color(hue, accent), AccentLine: sp.accentLine.color(hue, accent),
		Need: sp.need.color(hue, accent), NeedSoft: sp.needSoft.color(hue, accent), Work: sp.work.color(hue, accent),
		Err: sp.err.color(hue, accent), ErrSoft: sp.errSoft.color(hue, accent), Ok: sp.ok.color(hue, accent), OkSoft: sp.okSoft.color(hue, accent),
		Scrim: sp.scrim.color(hue, accent),
	}
}

type pair struct{ light, dark Palette }

var (
	cacheMu sync.Mutex
	cache   = map[[2]float32]*pair{}
)

// Palettes returns the light and dark palettes of a chrome hue, with the
// accent the window shows.
func Palettes(hue float32) (light, dark Palette) { return PalettesOf(hue, AccentHue.Peek()) }

// PalettesOf returns the light and dark palettes of a chrome hue and an
// accent hue.
func PalettesOf(hue, accent float32) (light, dark Palette) {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	k := [2]float32{hue, accent}
	p := cache[k]
	if p == nil {
		p = &pair{lightSpec.palette(hue, accent), darkSpec.palette(hue, accent)}
		cache[k] = p
	}
	return p.light, p.dark
}

// UITheme returns the ui.Theme of a palette, for Context.SetThemes.
func UITheme(p Palette, dark bool) *ui.Theme {
	t := ui.LightTheme()
	if dark {
		t = ui.DarkTheme()
	}
	t.Background = p.Base
	t.Surface, t.SurfaceHover, t.SurfacePressed = p.Fill2, p.Line2, p.Fill
	t.Border, t.BorderStrong = p.Line2, p.Line2
	t.Text, t.TextMuted = p.Text, p.Text3
	t.Accent, t.AccentHover, t.AccentPressed, t.AccentText = p.Accent, p.Accent, p.Accent, p.AccentInk
	t.Danger, t.Warning, t.Success = p.Err, p.Need, p.Ok
	t.Selection, t.Focus = p.AccentSoft, p.Accent
	t.FocusRingWidth = 1.5
	t.Inverse, t.InverseText = p.Text, p.Base
	t.Radius = 8
	t.FontSize = 13
	return t
}

// Hue is the chrome hue the windows show. Set it in a handler.
var Hue = ui.NewSignal[float32](DefaultHue)

// DefaultAccent is the hue of the violet accent.
const DefaultAccent = 296

// AccentHue is the hue of the accent the windows show. Set it in a handler.
var AccentHue = ui.NewSignal[float32](DefaultAccent)

// Accents are the hues of the accents settings.Accents names.
var Accents = map[string]float32{"violet": DefaultAccent, "blue": 255, "teal": 195, "green": 150, "orange": 55, "pink": 350}

// AccentOf returns the accent colour of a hue, in the light and the dark
// appearance, for a swatch.
func AccentOf(hue float32) (light, dark s.Color) {
	return lightSpec.accent.color(0, hue), darkSpec.accent.color(0, hue)
}

// Apply sets the themes of the current window from the hues, and again as
// they change. Call it once in the window's view.
func Apply() {
	c := ui.Current()
	ui.Watch(func() [2]float32 { return [2]float32{Hue.Get(), AccentHue.Get()} }, func(h, _ [2]float32) {
		l, d := PalettesOf(h[0], h[1])
		c.SetThemes(UITheme(l, false), UITheme(d, true))
	})
}

// HueOf returns the oklch hue of a colour, as the hue of a tuios theme's
// background, and whether it has one: a grey has none.
func HueOf(c s.Color) (float32, bool) {
	lin := func(v uint8) float64 {
		x := float64(v) / 255
		if x <= 0.04045 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	r, g, b := lin(c.R), lin(c.G), lin(c.B)
	l := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	m := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	q := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
	A := 1.9779984951*l - 2.4285922050*m + 0.4505937099*q
	B := 0.0259040371*l + 0.7827717662*m - 0.8086757660*q
	if math.Hypot(A, B) < 0.008 {
		return 0, false
	}
	h := math.Atan2(B, A) * 180 / math.Pi
	if h < 0 {
		h += 360
	}
	return float32(math.Round(h)), true
}

func token(pick func(*Palette) s.Color) func() s.Color {
	return func() s.Color {
		l, d := PalettesOf(Hue.Get(), AccentHue.Get())
		return s.LightDark(pick(&l), pick(&d))
	}
}

// Tokens for style attributes. Each follows the appearance and the hue.
var (
	Base       = token(func(p *Palette) s.Color { return p.Base })
	Pane       = token(func(p *Palette) s.Color { return p.Pane })
	Raised     = token(func(p *Palette) s.Color { return p.Raised })
	Well       = token(func(p *Palette) s.Color { return p.Well })
	Fill       = token(func(p *Palette) s.Color { return p.Fill })
	Fill2      = token(func(p *Palette) s.Color { return p.Fill2 })
	Sel        = token(func(p *Palette) s.Color { return p.Sel })
	Line       = token(func(p *Palette) s.Color { return p.Line })
	Line2      = token(func(p *Palette) s.Color { return p.Line2 })
	Text       = token(func(p *Palette) s.Color { return p.Text })
	Text2      = token(func(p *Palette) s.Color { return p.Text2 })
	Text3      = token(func(p *Palette) s.Color { return p.Text3 })
	Text4      = token(func(p *Palette) s.Color { return p.Text4 })
	Accent     = token(func(p *Palette) s.Color { return p.Accent })
	AccentInk  = token(func(p *Palette) s.Color { return p.AccentInk })
	AccentSoft = token(func(p *Palette) s.Color { return p.AccentSoft })
	AccentText = token(func(p *Palette) s.Color { return p.AccentText })
	FocusLine  = token(func(p *Palette) s.Color { return p.FocusLine })
	AccentLine = token(func(p *Palette) s.Color { return p.AccentLine })
	Need       = token(func(p *Palette) s.Color { return p.Need })
	NeedSoft   = token(func(p *Palette) s.Color { return p.NeedSoft })
	Work       = token(func(p *Palette) s.Color { return p.Work })
	Err        = token(func(p *Palette) s.Color { return p.Err })
	ErrSoft    = token(func(p *Palette) s.Color { return p.ErrSoft })
	Ok         = token(func(p *Palette) s.Color { return p.Ok })
	OkSoft     = token(func(p *Palette) s.Color { return p.OkSoft })
	Scrim      = token(func(p *Palette) s.Color { return p.Scrim })
)

// Sizes of the Iris Dusk layout, in DIPs.
const (
	SidebarWidth = 252
	TopBar       = 48
	PaneGap      = 8
	PaneRadius   = 10
	PaneHeader   = 36
)
