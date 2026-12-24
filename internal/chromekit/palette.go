// Package chromekit is the part of the chrome with no renderer in it: the
// colour tokens, the Palette and the rules that derive and contrast-check it
// (Derive), the per-depth rules (depth.go), the perceptual blend (oklab.go),
// the one focus and hover rule every list follows (rows.go), and the glyphs
// the chrome is drawn with (glyphs.go). Render code takes its colours from
// here and from the theme package, never from a literal; a lint holds it to
// that.
//
// It builds without lipgloss, so the daemon reads themes and colours with it
// and cmd/tuios-server carries no TUI. Package overlay draws panels and
// dialogs with it. NoColor is the one value that differs by build: see
// nocolor.go.
package chromekit

import (
	"image/color"
	"math"

	"github.com/charmbracelet/x/ansi"
)

// Palette is the semantic color set a panel is rendered with. Callers provide
// it, keeping this package independent of any particular theming system.
//
// The neutral ramp (Canvas, Panel, Surface, RowSel, Card) should step by
// luminance so surfaces read as layered without borders. Accent carries "this
// is the interactive thing"; Warn is reserved for destructive actions.
//
// The fields after Warning are derived: Derive fills them from the ones above,
// so a palette built by hand sets the base tokens and calls Derive once.
type Palette struct {
	Canvas   color.Color // darkest base
	Panel    color.Color // outer band / muted panel base
	Surface  color.Color // the floating panel fill
	RowSel   color.Color // the cursor row of a list that has the keyboard
	Card     color.Color // inset chip / input background
	Selected color.Color // strong selection tint

	Fg     color.Color // primary text
	FgDim  color.Color // secondary / hint text
	FgMute color.Color // tertiary / separators / disabled

	Accent       color.Color // interactive / brand
	AccentBright color.Color // brighter accent for icons/keys
	PillFg       color.Color // foreground that reads on saturated accent pills

	Warn    color.Color // destructive / reset
	Success color.Color // on / enabled
	Info    color.Color // informational
	Warning color.Color // caution

	// Attention marks a state that needs a person, such as an agent that
	// waits for input. Busy marks work in progress, such as a working agent.
	// Derive fills a nil one from Warning and Info.
	Attention color.Color
	Busy      color.Color

	// RowSelQuiet is the cursor row of a list that does not have the keyboard.
	// It stays visible, so the user can see where the cursor will be when the
	// list gets focus back, and it is quieter than RowSel, so only one list on
	// screen claims the keyboard.
	RowSelQuiet color.Color
	// Hover is the row under the pointer: a light wash over Surface.
	Hover color.Color
	// Edge is the ink of decorative structure on Surface: a panel's frame at
	// 16 colours, a divider. It aims at StructureTarget, not a floor.
	Edge color.Color

	// The status tints are grounds for a pill or a badge: the status colour
	// carried most of the way into Surface, so a badge reads as belonging to
	// its status without shouting. Write on one with Readable(status, tint).
	AccentTint  color.Color
	SuccessTint color.Color
	WarningTint color.Color
	WarnTint    color.Color

	// ScrollThumb and ScrollTrack draw a scrollbar on Surface.
	ScrollThumb color.Color
	ScrollTrack color.Color

	// Depth is the colour depth the palette was built for.
	Depth Depth
	// Framed says a panel draws a hairline frame round itself, because its
	// Surface is not a colour the terminal can tell from what is around it, or
	// because the host asked for framed panels (see SetFramePanels).
	Framed bool

	// Wait says the dialog takes no answer yet, so its answers draw dim and with
	// no cursor. Derive leaves it alone: it is the host's, set per dialog.
	Wait bool

	// Frame is the ink of a dialog's or a framed panel's frame line, for a host
	// that draws its overlays' frames like its own window borders. Nil keeps
	// FgMute on a dialog and Edge on a panel. Derive leaves it alone: it is the
	// host's, set per client on the palette it renders with.
	Frame color.Color
}

// Derive fills p's derived tokens from its base tokens at the current depth
// and holds every ink to its floor on every ground it is promised on. It is the
// one place a palette's pairs are measured: the constant ramp, a theme's own
// chrome surface and the light-ground ramp all come through here, so none of
// them can drift from the others.
//
// At 256 colours the grounds are expected on the grey ramp already (see To256)
// and every measurement is of the palette entry that will be drawn. At 16
// colours nothing is derived by blending: the grounds are the terminal's own,
// and the tokens are slots and attributes.
func Derive(p Palette) Palette {
	d := CurrentDepth()
	p.Depth = d
	if p.Attention == nil {
		p.Attention = p.Warning
	}
	if p.Busy == nil {
		p.Busy = p.Info
	}
	if FramePanels() || CurrentLook().Framed() {
		p.Framed = true
	}
	if d == Depth16 {
		return derive16(p)
	}
	p.liftInks()
	p.RowSel = p.selGround(selTint)
	p.RowSelQuiet = p.selGround(selTintQuiet)
	if p.Hover == nil {
		p.Hover = MixColors(p.Surface, ContrastText(p.Surface), hoverWash)
	}
	p.AccentTint = MixColors(p.Accent, p.Surface, statusTint)
	p.SuccessTint = MixColors(p.Success, p.Surface, statusTint)
	p.WarningTint = MixColors(p.Warning, p.Surface, statusTint)
	p.WarnTint = MixColors(p.Warn, p.Surface, statusTint)
	if d == Depth256 {
		s := To256(p.Surface)
		p.Canvas, p.Panel = apart256(p.Canvas, s), apart256(p.Panel, s)
		p.RowSel, p.Card = apart256(p.RowSel, s), apart256(p.Card, s)
		p.RowSelQuiet, p.Hover = apart256(p.RowSelQuiet, s), apart256(p.Hover, s)
		p.Surface = s
		p.AccentTint, p.SuccessTint = To256(p.AccentTint), To256(p.SuccessTint)
		p.WarningTint, p.WarnTint = To256(p.WarningTint), To256(p.WarnTint)
	}
	p.Edge = Shown(Structure(p.Surface))
	p.ScrollTrack = p.Edge
	p.checkContrast()
	p.ScrollThumb = p.FgMute
	p.PillFg = Shown(ContrastText(Shown(p.Accent)))
	return p
}

const hoverWash = 0.06

const statusTint = 0.78

const (
	selTint      = 0.8
	selTintQuiet = 0.9
	selTintMax   = 0.96
	selTintStep  = 0.02
)

func (p *Palette) liftInks() {
	for _, ink := range [...]*color.Color{&p.Warn, &p.Success, &p.Info, &p.Warning, &p.Attention, &p.Busy} {
		if *ink != nil {
			*ink = FixLightness(*ink, p.Surface, MarkFloor)
		}
	}
}

func (p *Palette) checkContrast() {
	grounds := [...]color.Color{p.Surface, p.RowSel, p.RowSelQuiet, p.Hover}
	for _, g := range grounds {
		p.Fg = ReadableAt(p.Fg, g, ContrastFloor)
		p.FgDim = ReadableAt(p.FgDim, g, ContrastFloor)
	}
	p.Fg = ReadableAt(p.Fg, p.Card, ContrastFloor)
	p.Fg = ReadableAt(p.Fg, p.Panel, ContrastFloor)
	for _, g := range [...]color.Color{p.Panel, p.Card} {
		p.FgDim = ReadableAt(p.FgDim, g, ContrastFloor)
	}
	for _, g := range [...]color.Color{p.Surface, p.RowSel, p.RowSelQuiet, p.Panel, p.Canvas} {
		p.FgMute = ReadableAt(p.FgMute, g, MarkFloor)
	}
}

func (p Palette) selGround(t float64) color.Color {
	g := MixColors(p.Accent, p.Surface, t)
	for ; t < selTintMax && !p.inksReadOn(g); t += selTintStep {
		g = MixColors(p.Accent, p.Surface, t)
	}
	return g
}

func (p Palette) inksReadOn(g color.Color) bool {
	for _, ink := range [...]color.Color{p.Warn, p.Success, p.Info, p.Warning} {
		if ink == nil {
			continue
		}
		if ContrastRatio(ink, g) < min(MarkFloor, ContrastRatio(ink, p.Surface)) {
			return false
		}
	}
	return true
}

func derive16(p Palette) Palette {
	p.Canvas, p.Panel, p.Surface, p.RowSel, p.Card = NoColor, NoColor, NoColor, NoColor, NoColor
	p.RowSelQuiet, p.Hover = NoColor, NoColor
	p.AccentTint, p.SuccessTint, p.WarningTint, p.WarnTint = NoColor, NoColor, NoColor, NoColor
	p.Edge, p.ScrollTrack, p.ScrollThumb = Slot(8), Slot(8), Slot(8)
	p.PillFg = NoColor
	p.Framed = true
	return p
}

func apart256(c, surface color.Color) color.Color {
	q := To256(c)
	if q != surface {
		return q
	}
	g, ok := q.(ansi.IndexedColor)
	if !ok {
		return q
	}
	if g < 232 {
		return nearestApart(c, surface)
	}
	dir := 1
	switch lc, ls := relativeLuminance(c), relativeLuminance(surface); {
	case lc < ls:
		dir = -1
	case lc == ls && ls > 0.18:
		dir = -1
	}
	return Grey(int(g) - 232 + dir)
}

func nearestApart(c, surface color.Color) color.Color {
	v := toLab(c)
	darker := relativeLuminance(c) <= relativeLuminance(surface)
	ls := relativeLuminance(surface)
	tinted := math.Hypot(v.a, v.b) >= greyChroma
	best, bestD := surface, math.Inf(1)
	for i, e := range xterm256Lab() {
		q := ansi.IndexedColor(uint8(16 + i)) // #nosec G115 -- i is within [0, 239].
		if q == surface || (tinted && math.Hypot(e.a, e.b) < greyChroma) {
			continue
		}
		if lq := relativeLuminance(q); (lq < ls) != darker {
			continue
		}
		dl, da, db := v.l-e.l, v.a-e.a, v.b-e.b
		d := dl*dl + da*da + db*db
		if tinted {
			dh := math.Abs(math.Atan2(e.b, e.a) - math.Atan2(v.b, v.a))
			if dh > math.Pi {
				dh = 2*math.Pi - dh
			}
			dc := math.Hypot(e.a, e.b) - math.Hypot(v.a, v.b)
			d = dh*dh + dl*dl + 4*dc*dc
		}
		if d < bestD {
			best, bestD = q, d
		}
	}
	return best
}

// Apart256 is the step a ground c takes at 256 colours beside surface, the
// same step Derive gives the panel and the cursor row: To256(c), moved off
// surface's own entry when the two land on it.
func Apart256(c, surface color.Color) color.Color { return apart256(c, To256(surface)) }

// FrameInk is the colour a frame is drawn in: the palette's Frame, or
// fallback when the palette has none.
func (p Palette) FrameInk(fallback color.Color) color.Color {
	if p.Frame != nil {
		return p.Frame
	}
	return fallback
}
