package token

import (
	"errors"
	"image/color"
	"math"
)

// Seeds are the whole input of a theme. Only Accent is required. A nil field
// is derived from the others.
type Seeds struct {
	// Ground is the background everything sits on. Nil means a dark neutral.
	// A host that knows the terminal's background (OSC 11, COLORFGBG) passes it.
	Ground color.Color
	// Ink is the body text colour. Nil means the most readable near-neutral
	// on Ground, tinted with its hue.
	Ink color.Color
	// Accent is the one brand colour: selection, focus, primary actions.
	Accent color.Color
	// Success, Warning, Danger and Info are the status colours. A nil one
	// takes the matching ANSI slot when ANSI is set, else a built-in hue at
	// the accent's lightness and chroma.
	Success, Warning, Danger, Info color.Color
	// ANSI is the terminal's sixteen-colour palette, when known. It is what
	// a 16-colour fit measures against. Nil means the xterm defaults.
	ANSI []color.Color
}

// ErrNoAccent is returned by Derive when Seeds.Accent is nil.
var ErrNoAccent = errors.New("token: the accent seed is required")

// Ground is a level of the elevation ramp.
type Ground uint8

const (
	// Canvas is the ground seed itself: the screen.
	Canvas Ground = iota
	// Sunken is one step below the canvas: inputs, wells.
	Sunken
	// Surface is one step above: panels, sidebars.
	Surface
	// Raised is two steps above: cards, popovers.
	Raised
	// Overlay is three steps above: dialogs, menus.
	Overlay
	nGround
)

// Family is a colour family with a solid, a tint and a text token.
type Family uint8

const (
	Accent Family = iota
	Success
	Warning
	Danger
	Info
	nFamily
)

// State is a set of interaction states. States combine: Selected|Hover is a
// selected row under the pointer, and resolves to one answer like any other.
type State uint8

const (
	// Hover is the pointer over the thing: one step toward the ink.
	Hover State = 1 << iota
	// Pressed is the thing held down: one and three quarter steps toward
	// the ink.
	Pressed
	// Selected is the accent tint.
	Selected
	// Focused marks keyboard focus. With Selected it makes the tint stronger.
	Focused
	// Disabled drops hover and pressed, and draws ink at the faint tier.
	Disabled
	nState = 1 << 5
)

const (
	stepDark  = 0.045
	stepLight = 0.035
	liftFloor = 0.2
	lightAt   = 0.6

	floorFg    = 7.0
	floorMuted = 4.5
	floorFaint = 3.0
	floorText  = 4.5
	floorLine  = 1.4

	stateStep = 0.05

	tintSelected = 0.18
	tintFocused  = 0.26
	tintFamily   = 0.22
)

// Theme is a theme derived from seeds, in 24-bit colour. Fit turns it into
// the colours a terminal of a given depth shows.
type Theme struct {
	dark        bool
	step, dir   float64
	ground, ink RGB
	fam         [nFamily]RGB
	ramp        [nGround]RGB
	ansi        [16]RGB
	ansiKnown   bool
	exact       exact
}

// Derive builds a theme from seeds.
func Derive(s Seeds) (*Theme, error) {
	if s.Accent == nil {
		return nil, ErrNoAccent
	}
	t := &Theme{ansi: xtermANSI}
	if len(s.ANSI) >= 16 {
		for i := range 16 {
			if s.ANSI[i] != nil {
				t.ansi[i] = RGBOf(s.ANSI[i])
			}
		}
		t.ansiKnown = true
	}
	t.ground = RGB{0x16, 0x16, 0x1a}
	if s.Ground != nil {
		t.ground = RGBOf(s.Ground)
	}
	g := t.ground.Lab()
	t.dark = g.L < lightAt
	t.step = stepLight
	if t.dark {
		t.step = stepDark
	}
	t.dir = 1
	if g.L+3*t.step > 0.98 {
		t.dir = -1
	}
	if s.Ink != nil {
		t.ink = RGBOf(s.Ink)
	} else {
		l := 0.22
		if t.dark {
			l = 0.93
		}
		c := min(g.Chroma(), 0.02)
		t.ink = readableRGB(LCh(l, c, g.Hue()).RGB(), t.ground, floorFg)
	}
	accent := RGBOf(s.Accent)
	t.fam[Accent] = accent
	a := accent.Lab()
	hues := [nFamily]float64{Success: 145, Warning: 75, Danger: 25, Info: 250}
	slots := [nFamily]int{Success: 2, Warning: 3, Danger: 1, Info: 4}
	given := [nFamily]color.Color{Success: s.Success, Warning: s.Warning, Danger: s.Danger, Info: s.Info}
	for f := Success; f < nFamily; f++ {
		switch {
		case given[f] != nil:
			t.fam[f] = RGBOf(given[f])
		case t.ansiKnown:
			t.fam[f] = t.ansi[slots[f]]
		default:
			t.fam[f] = LCh(max(a.L, 0.55), max(a.Chroma(), 0.1), hues[f]).RGB()
		}
	}
	t.ramp[Canvas] = t.ground
	t.ramp[Sunken] = t.shift(t.ground, -t.dir)
	t.ramp[Surface] = t.shift(t.ground, t.dir)
	t.ramp[Raised] = t.shift(t.ground, 2*t.dir)
	t.ramp[Overlay] = t.shift(t.ground, 3*t.dir)
	if t.dir < 0 {
		t.ramp[Overlay] = Mix(t.ground, RGB{255, 255, 255}, 0.85)
	}
	return t, nil
}

// MustDerive is Derive for seeds known to be valid. It panics on an error.
func MustDerive(s Seeds) *Theme {
	t, err := Derive(s)
	if err != nil {
		panic(err)
	}
	return t
}

// Dark reports whether the ground is dark: OKLab lightness below 0.6.
func (t *Theme) Dark() bool { return t.dark }

// Ground is a level of the ramp in 24-bit colour.
func (t *Theme) Ground(g Ground) RGB { return t.ramp[g%nGround] }

// Ink is the body text seed, or the one derived for the ground.
func (t *Theme) Ink() RGB { return t.ink }

// Family is the seed colour of a family.
func (t *Theme) Family(f Family) RGB { return t.fam[f%nFamily] }

func (t *Theme) shift(c RGB, k float64) RGB { return shiftBy(c, k, t.step) }

func shiftBy(c RGB, k, step float64) RGB {
	if k == 0 {
		return c
	}
	v := c.Lab()
	if k > 0 && v.L < liftFloor {
		v.L = max(v.L+k*step, liftFloor+(k-1)*step)
	} else {
		v.L += k * step
	}
	return v.RGB()
}

func (t *Theme) toward(c RGB, k float64) RGB {
	if t.ink.Lab().L >= c.Lab().L {
		return shiftBy(c, k, stateStep)
	}
	return shiftBy(c, -k, stateStep)
}

func (t *Theme) raise(c RGB) RGB { return shiftBy(c, 2, stateStep) }

func (t *Theme) raises(c RGB) bool {
	return t.raise(c).Lab().L-c.Lab().L >= 1.5*stateStep
}

func (t *Theme) fill(g Ground, s State) RGB {
	if s&Disabled != 0 {
		s &^= Hover | Pressed
	}
	c := t.ramp[g]
	x := &t.exact
	switch {
	case s&(Selected|Focused) == Selected|Focused && x.hasFoc:
		c = x.foc
	case s&Selected != 0 && x.hasSel:
		c = x.sel
	case s&Selected == 0 && s&Pressed != 0 && !t.dark && t.raises(c):
		if s&Hover != 0 {
			return shiftBy(c, 3, stateStep)
		}
		return t.raise(c)
	case s&Selected == 0 && s&(Hover|Pressed) != 0 && x.hov:
		c = x.hover
		switch {
		case s&(Pressed|Hover) == Pressed|Hover:
			c = t.toward(c, 1)
		case s&Pressed != 0:
			c = t.toward(c, 0.5)
		}
		return c
	case s&Selected != 0:
		if v := c.Lab(); t.dark && v.L < liftFloor {
			v.L = liftFloor
			c = v.RGB()
		}
		k := tintSelected
		if s&Focused != 0 {
			k = tintFocused
		}
		c = Mix(c, t.fam[Accent], k)
	}
	switch {
	case s&Pressed != 0 && !t.dark && t.raises(c):
		c = t.raise(c)
	case s&(Pressed|Hover) == Pressed|Hover:
		c = t.toward(c, 2.25)
	case s&Pressed != 0:
		c = t.toward(c, 1.75)
	case s&Hover != 0:
		c = t.toward(c, 1)
	}
	return c
}

// Scrim dims and desaturates c, for what sits behind a modal: lightness down
// 35%, chroma down 60%.
func (t *Theme) Scrim(c RGB) RGB {
	v := c.Lab()
	if t.dark {
		v.L *= 0.65
	} else {
		v.L = v.L*0.86 + 0.02
	}
	v.A *= 0.4
	v.B *= 0.4
	return v.RGB()
}

func readableRGB(c, g RGB, floor float64) RGB {
	if Contrast(c, g) >= floor {
		return c
	}
	v := c.Lab()
	up := Contrast(RGB{255, 255, 255}, g) >= Contrast(RGB{}, g)
	best := c
	for _, dir := range [2]bool{up, !up} {
		end := 0.0
		if dir {
			end = 1
		}
		if Contrast(Lab{end, v.A, v.B}.RGB(), g) < floor {
			if e := (Lab{end, v.A, v.B}).RGB(); Contrast(e, g) > Contrast(best, g) {
				best = e
			}
			continue
		}
		gl := Luminance(g)
		lo, hi := v.L, end
		for range 16 {
			mid := (lo + hi) / 2
			if ratio(Lab{mid, v.A, v.B}.luminance(), gl) >= floor {
				hi = mid
			} else {
				lo = mid
			}
		}
		out := Lab{hi, v.A, v.B}.RGB()
		for i := 0; i < 50 && Contrast(out, g) < floor; i++ {
			if dir {
				hi = min(1, hi+0.002)
			} else {
				hi = max(0, hi-0.002)
			}
			out = Lab{hi, v.A, v.B}.RGB()
		}
		return out
	}
	return best
}

func solid(c RGB) RGB {
	if Contrast(onLight, c) >= floorText || Contrast(onDark, c) >= floorText {
		return c
	}
	v := c.Lab()
	lo, hi := 0.0, v.L
	for range 16 {
		mid := (lo + hi) / 2
		if Contrast(onLight, Lab{mid, v.A, v.B}.RGB()) >= floorText {
			lo = mid
		} else {
			hi = mid
		}
	}
	return Lab{lo, v.A, v.B}.RGB()
}

var (
	onLight = RGB{255, 252, 245}
	onDark  = RGB{20, 20, 24}
)

func onSolid(c RGB) RGB {
	if Contrast(onDark, c) > Contrast(onLight, c) {
		return onDark
	}
	return onLight
}

func hueGap(a, b Lab) float64 {
	d := math.Abs(a.Hue() - b.Hue())
	if d > 180 {
		d = 360 - d
	}
	return d
}
