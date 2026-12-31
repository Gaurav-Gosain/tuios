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
	// Base is the window frame and stage behind the panes; SidebarBg the
	// left rail; Pane the terminal panes and panels; PaneHdr and
	// PaneHdrFocus the pane header tints; SessionCard and NavActive the
	// violet active sidebar surfaces; Raised and AskCard dialogs and the
	// question card; Well inputs and tool-call cards.
	Base, SidebarBg, Pane, PaneHdr, PaneHdrFocus, SessionCard, NavActive, Raised, AskCard, Well s.Color
	// Fill and Fill2 are key caps and secondary buttons; Sel a selected
	// row; Line and Line2 hairlines and rings.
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
	base, sidebarBg, pane, paneHdr, paneHdrFocus, sessionCard, navActive, raised, askCard, well,
	fill, fill2, sel, line, line2,
	text, text2, text3, text4, accent, accentInk, accentSoft, accentText, focusLine, accentLine,
	need, needSoft, work, err, errSoft, ok, okSoft, scrim tok
}

var darkSpec = spec{
	base: chrome(0.20, 0.022, 1), sidebarBg: chrome(0.232, 0.026, 1), pane: chrome(0.238, 0.026, 1),
	paneHdr: chrome(0.278, 0.028, 1), paneHdrFocus: tint(0.302, 0.044, -6, 1),
	sessionCard: tint(0.295, 0.042, -6, 1), navActive: tint(0.332, 0.052, -6, 1),
	raised: chrome(0.272, 0.028, 1), askCard: chrome(0.292, 0.032, 1), well: chrome(0.208, 0.024, 1),
	fill: fixed(1, 0, 0, 0.075), fill2: fixed(1, 0, 0, 0.12), sel: tint(0.308, 0.046, -6, 1),
	line: fixed(1, 0, 0, 0.095), line2: fixed(1, 0, 0, 0.16),
	text: chrome(0.96, 0.006, 1), text2: chrome(0.84, 0.018, 1), text3: chrome(0.75, 0.022, 1), text4: chrome(0.705, 0.022, 1),
	accent: tint(0.79, 0.125, 0, 1), accentInk: tint(0.20, 0.04, -4, 1), accentSoft: tint(0.79, 0.125, 0, 0.17), accentText: tint(0.84, 0.11, 0, 1),
	focusLine: tint(0.77, 0.135, 0, 0.85), accentLine: tint(0.77, 0.135, 0, 0.58),
	need: fixed(0.82, 0.115, 58, 1), needSoft: fixed(0.82, 0.115, 58, 0.16), work: tint(0.80, 0.12, 0, 1),
	err: fixed(0.74, 0.15, 18, 1), errSoft: fixed(0.74, 0.15, 18, 0.15), ok: fixed(0.82, 0.13, 152, 1), okSoft: fixed(0.82, 0.13, 152, 0.15),
	scrim: chrome(0.1, 0.02, 0.55),
}

var lightSpec = spec{
	base: chrome(0.948, 0.012, 1), sidebarBg: chrome(0.935, 0.015, 1), pane: fixed(1, 0, 0, 1),
	paneHdr: chrome(0.976, 0.007, 1), paneHdrFocus: tint(0.955, 0.024, -4, 1),
	sessionCard: fixed(1, 0, 0, 1), navActive: tint(0.915, 0.036, -4, 1),
	raised: fixed(1, 0, 0, 1), askCard: chrome(0.968, 0.012, 1), well: chrome(0.962, 0.010, 1),
	fill: chrome(0.25, 0.03, 0.055), fill2: chrome(0.25, 0.03, 0.095), sel: tint(0.945, 0.028, -4, 1),
	line: chrome(0.25, 0.03, 0.10), line2: chrome(0.25, 0.03, 0.17),
	text: chrome(0.22, 0.022, 1), text2: chrome(0.38, 0.024, 1), text3: chrome(0.45, 0.024, 1), text4: chrome(0.48, 0.024, 1),
	accent: tint(0.48, 0.18, -4, 1), accentInk: fixed(1, 0, 0, 1), accentSoft: tint(0.52, 0.17, -4, 0.13), accentText: tint(0.45, 0.18, -4, 1),
	focusLine: tint(0.54, 0.17, -4, 0.85), accentLine: tint(0.52, 0.17, -4, 0.50),
	need: fixed(0.48, 0.145, 48, 1), needSoft: fixed(0.70, 0.14, 52, 0.16), work: tint(0.46, 0.18, -4, 1),
	err: fixed(0.49, 0.18, 22, 1), errSoft: fixed(0.58, 0.18, 22, 0.13), ok: fixed(0.46, 0.13, 152, 1), okSoft: fixed(0.60, 0.13, 152, 0.13),
	scrim: chrome(0.25, 0.03, 0.24),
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
		Base: sp.base.color(hue, accent), SidebarBg: sp.sidebarBg.color(hue, accent), Pane: sp.pane.color(hue, accent),
		PaneHdr: sp.paneHdr.color(hue, accent), PaneHdrFocus: sp.paneHdrFocus.color(hue, accent),
		SessionCard: sp.sessionCard.color(hue, accent), NavActive: sp.navActive.color(hue, accent),
		Raised: sp.raised.color(hue, accent), AskCard: sp.askCard.color(hue, accent), Well: sp.well.color(hue, accent),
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
	t.Danger, t.Warning, t.Success = p.Err, p.AccentText, p.Ok
	t.Selection, t.Focus = p.AccentSoft, p.Accent
	t.FocusRingWidth = 1.5
	if dark {
		t.Inverse, t.InverseText = p.Raised, p.Text
		t.ScrollbarWidth = 4
		t.ScrollbarStyle = ui.ScrollbarStyle{
			TrackWidth: 8,
			ThumbWidth: 4,
			Radius:     2,
			MinLength:  28,
			Thumb:      s.RGBA(255, 255, 255, 0.22),
			Hover:      s.RGBA(255, 255, 255, 0.42),
			Active:     s.RGBA(255, 255, 255, 0.56),
		}
	} else {
		t.Inverse, t.InverseText = p.Text, p.Base
		t.ScrollbarWidth = 4
		t.ScrollbarStyle = ui.ScrollbarStyle{
			TrackWidth: 8,
			ThumbWidth: 4,
			Radius:     2,
			MinLength:  28,
			Thumb:      s.RGBA(0, 0, 0, 0.18),
			Hover:      s.RGBA(0, 0, 0, 0.36),
			Active:     s.RGBA(0, 0, 0, 0.50),
		}
	}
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

var (
	appliedMu sync.Mutex
	applied   = map[*ui.Context]bool{}
)

// Apply sets the themes of the current window from the hues, and again as
// they change, and follows desktop high-contrast and text-scale preferences.
// Call it once in the window's view.
func Apply() {
	c := ui.Current()
	appliedMu.Lock()
	if applied[c] {
		appliedMu.Unlock()
		return
	}
	applied[c] = true
	appliedMu.Unlock()
	ui.OnCleanup(func() {
		appliedMu.Lock()
		delete(applied, c)
		appliedMu.Unlock()
	})
	ui.Watch(func() [3]float32 {
		hc := float32(0)
		if c.Preferences().HighContrast {
			hc = 1
		}
		return [3]float32{Hue.Get(), AccentHue.Get(), hc}
	}, func(h, _ [3]float32) {
		l, d := PalettesOf(h[0], h[1])
		lt, dt := UITheme(l, false), UITheme(d, true)
		if h[2] != 0 {
			hcPref := ui.Preferences{HighContrast: true}
			lt = lt.WithPreferences(hcPref)
			dt = dt.WithPreferences(hcPref)
		}
		c.SetThemes(lt, dt)
	})
	prevScale := float32(1)
	ui.Watch(func() float32 {
		ts := c.Preferences().TextScale
		if ts <= 0 {
			return 1
		}
		return ts
	}, func(ts, _ float32) {
		if ts != prevScale {
			c.SetZoom(c.Zoom() * (ts / prevScale))
			prevScale = ts
		}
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
	Base         = token(func(p *Palette) s.Color { return p.Base })
	SidebarBg    = token(func(p *Palette) s.Color { return p.SidebarBg })
	Pane         = token(func(p *Palette) s.Color { return p.Pane })
	PaneHdr      = token(func(p *Palette) s.Color { return p.PaneHdr })
	PaneHdrFocus = token(func(p *Palette) s.Color { return p.PaneHdrFocus })
	SessionCard  = token(func(p *Palette) s.Color { return p.SessionCard })
	NavActive    = token(func(p *Palette) s.Color { return p.NavActive })
	Raised       = token(func(p *Palette) s.Color { return p.Raised })
	AskCard      = token(func(p *Palette) s.Color { return p.AskCard })
	Well         = token(func(p *Palette) s.Color { return p.Well })
	Fill         = token(func(p *Palette) s.Color { return p.Fill })
	Fill2        = token(func(p *Palette) s.Color { return p.Fill2 })
	Sel          = token(func(p *Palette) s.Color { return p.Sel })
	Line         = token(func(p *Palette) s.Color { return p.Line })
	Line2        = token(func(p *Palette) s.Color { return p.Line2 })
	Text         = token(func(p *Palette) s.Color { return p.Text })
	Text2        = token(func(p *Palette) s.Color { return p.Text2 })
	Text3        = token(func(p *Palette) s.Color { return p.Text3 })
	Text4        = token(func(p *Palette) s.Color { return p.Text4 })
	Accent       = token(func(p *Palette) s.Color { return p.Accent })
	AccentInk    = token(func(p *Palette) s.Color { return p.AccentInk })
	AccentSoft   = token(func(p *Palette) s.Color { return p.AccentSoft })
	AccentText   = token(func(p *Palette) s.Color { return p.AccentText })
	FocusLine    = token(func(p *Palette) s.Color { return p.FocusLine })
	AccentLine   = token(func(p *Palette) s.Color { return p.AccentLine })
	Need         = token(func(p *Palette) s.Color { return p.Need })
	NeedSoft     = token(func(p *Palette) s.Color { return p.NeedSoft })
	Work         = token(func(p *Palette) s.Color { return p.Work })
	Err          = token(func(p *Palette) s.Color { return p.Err })
	ErrSoft      = token(func(p *Palette) s.Color { return p.ErrSoft })
	Ok           = token(func(p *Palette) s.Color { return p.Ok })
	OkSoft       = token(func(p *Palette) s.Color { return p.OkSoft })
	Scrim        = token(func(p *Palette) s.Color { return p.Scrim })
)

// Sizes of the Iris Dusk layout, measured from ref-iris-*.png (in DIPs).
const (
	SidebarWidth = 252
	TopBar       = 58
	PaneGap      = 12
	PaneOuter    = 12
	PaneRadius   = 12
	PaneHeader   = 42
)
