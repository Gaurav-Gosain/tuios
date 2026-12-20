package token

import "math"

// Depth is how many colours reach the terminal.
type Depth uint8

const (
	// TrueColor is 24-bit colour: the theme as derived.
	TrueColor Depth = iota
	// Color256 is the xterm 256-colour palette.
	Color256
	// Color16 is the sixteen ANSI slots. There are no fills: states are
	// attributes and grounds are the terminal's own background.
	Color16
	// NoColor is attributes only, for NO_COLOR or a terminal with no colour.
	NoColor
)

// String names the depth.
func (d Depth) String() string {
	switch d {
	case Color256:
		return "256"
	case Color16:
		return "16"
	case NoColor:
		return "none"
	}
	return "truecolor"
}

// Pen is how to draw text: a colour and attributes.
type Pen struct {
	Color Color
	Attrs Attr
}

// Inks are the three text tiers on one ground.
type Inks struct {
	// Fg is body text, at 7:1 or better.
	Fg Pen
	// Muted is secondary text, at 4.5:1 or better.
	Muted Pen
	// Faint is for marks, separators and disabled text, at 3:1 or better.
	Faint Pen
}

// Fill is the ground of a thing in a state.
type Fill struct {
	Bg    Color
	Attrs Attr
	// Bar asks for a one-cell accent bar at the left edge: selected and focused.
	Bar bool
}

// Fam is a colour family on one ground in one state.
type Fam struct {
	// Solid is the family colour as a fill, such as a primary button.
	Solid Color
	// OnSolid is text on Solid.
	OnSolid Color
	// Tint is the family colour carried most of the way into the ground: a
	// quiet fill for a badge. It is Default at 16 colours and below.
	Tint Color
	// Text is the family colour as text that reads on the ground. At 16
	// colours its attributes mark status when the slots cannot be told apart.
	Text Pen
}

// Lines are the line tokens on one ground.
type Lines struct {
	// Border is structure only, at 1.4:1.
	Border Color
	// Strong is a border that must be seen, at 3:1.
	Strong Color
	// Ring marks keyboard focus.
	Ring Color
}

// Fitted is a theme resolved for one depth. Every colour it hands out is one
// the terminal shows at that depth, and every contrast floor is measured on
// what is shown. A Fitted is never changed after Fit, so it is safe to share
// between goroutines. Lookups are array indexes.
type Fitted struct {
	depth  Depth
	dark   bool
	fill   [nGround][nState]Fill
	ink    [nGround][nState]Inks
	fam    [nFamily][nGround][nState]Fam
	lines  [nGround]Lines
	shadow Color
	series [6]Color
	ground RGB
	inkRGB RGB
	ansi   [16]RGB
	exact  exact
}

// Depth is the depth the theme was fitted for.
func (f *Fitted) Depth() Depth { return f.depth }

// Dark reports whether the theme has a dark ground.
func (f *Fitted) Dark() bool { return f.dark }

// Fill is the ground of a thing on level g in state s.
func (f *Fitted) Fill(g Ground, s State) Fill { return f.fill[g%nGround][s%nState] }

// Ink is the text tiers for a thing on level g in state s.
func (f *Fitted) Ink(g Ground, s State) Inks { return f.ink[g%nGround][s%nState] }

// Family is family fm for a thing on level g in state s.
func (f *Fitted) Family(fm Family, g Ground, s State) Fam {
	return f.fam[fm%nFamily][g%nGround][s%nState]
}

// Lines is the line tokens on level g.
func (f *Fitted) Lines(g Ground) Lines { return f.lines[g%nGround] }

// Shadow is the colour of a drop shadow on the canvas. It is Default at 16
// colours and below, where a host draws no shadow.
func (f *Fitted) Shadow() Color { return f.shadow }

// Series is chart series colour i, 0 to 5, readable at 3:1 on the canvas.
func (f *Fitted) Series(i int) Color { return f.series[((i%6)+6)%6] }

// Shown is the colour the terminal shows for c, as a ground. Default is the
// ground seed. ANSI slots are the terminal's palette when the seeds gave it.
func (f *Fitted) Shown(c Color) RGB {
	switch c.Kind() {
	case KindANSI:
		return f.ansi[c.Index()]
	case KindIndexed:
		return XTerm[c.Index()]
	case KindRGB:
		v, _ := c.RGB()
		return v
	}
	return f.ground
}

const jnd = 0.02

// Distinct reports whether a and b look different at this depth. A design can
// outline a panel whose fill would not show.
func (f *Fitted) Distinct(a, b Color) bool {
	if a == b {
		return false
	}
	return dist2(f.Shown(a).Lab(), f.Shown(b).Lab()) >= jnd*jnd
}

// On is the text tiers for an arbitrary fill bg, such as a family solid. It
// does the contrast work each call, so a hot path should keep the result.
func (f *Fitted) On(bg RGB) Inks {
	switch f.depth {
	case Color16, NoColor:
		return f.ink[Canvas][0]
	}
	return f.inks(bg)
}

// Fit resolves the theme for depth d.
func (t *Theme) Fit(d Depth) *Fitted {
	f := &Fitted{depth: d, dark: t.dark, ground: t.ground, inkRGB: t.ink, ansi: t.ansi}
	if d == TrueColor {
		f.exact = t.exact
	}
	switch d {
	case Color16, NoColor:
		f.fit16(t, d == NoColor)
	default:
		f.fitColor(t)
	}
	return f
}

func (f *Fitted) col(c RGB) Color {
	if f.depth == Color256 {
		return Indexed(To256(c))
	}
	return Truecolor(c)
}

func (f *Fitted) readable(c, g RGB, floor float64) Color {
	r := readableRGB(c, g, floor)
	if f.depth != Color256 {
		return Truecolor(r)
	}
	return Indexed(readable256(r, c, g, floor))
}

func readable256(r, c, g RGB, floor float64) uint8 {
	if q := To256(r); Contrast(XTerm[q], g) >= floor {
		return q
	}
	v := c.Lab()
	vc := v.Chroma()
	gl := Luminance(g)
	reads := func(e *entry) bool {
		hi, lo := max(e.lum, gl), min(e.lum, gl)
		return (hi+0.05)/(lo+0.05) >= floor
	}
	best, bd := -1, math.Inf(1)
	for i := range cube {
		e := &cube[i]
		if vc < greyChroma && !e.grey {
			continue
		}
		if d := hueDistTo(v, vc, e); d < bd && reads(e) {
			best, bd = int(e.idx), d
		}
	}
	if best < 0 {
		if Contrast(XTerm[231], g) >= Contrast(XTerm[16], g) {
			return 231
		}
		return 16
	}
	return uint8(best) // #nosec G115 -- best is a palette index.
}

func apart(c RGB, avoid []uint8, from float64, dir float64) uint8 {
	v := c.Lab()
	vc := v.Chroma()
	q := To256(c)
	grey := greyEntry(int(q))
	for _, strict := range [2]bool{true, false} {
		best, bd := -1, math.Inf(1)
		for i := range cube {
			e := &cube[i]
			if (strict && e.grey != grey) || (dir != 0 && (e.lab.L-from)*dir <= 0) || near(avoid, e) {
				continue
			}
			if d := hueDistTo(v, vc, e); d < bd {
				best, bd = int(e.idx), d
			}
		}
		if best >= 0 {
			return uint8(best) // #nosec G115 -- best is a palette index.
		}
	}
	return q
}

func near(l []uint8, e *entry) bool {
	for _, x := range l {
		if dist2(cube[x-16].lab, e.lab) < jnd*jnd {
			return true
		}
	}
	return false
}

const hueBound = 15

func sameFamily(c RGB, base uint8, avoid []uint8, from, dir float64) (uint8, bool) {
	b := &cube[base-16]
	v := c.Lab()
	for _, d := range [2]float64{dir, 0} {
		best, bd := -1, math.Inf(1)
		for i := range cube {
			e := &cube[i]
			if e.grey != b.grey || (!b.grey && hueGapTo(b.hue, e) > hueBound) || near(avoid, e) {
				continue
			}
			if d != 0 && (e.lab.L-from)*d <= 0 {
				continue
			}
			if x := dist2(v, e.lab); x < bd {
				best, bd = int(e.idx), x
			}
		}
		if best >= 0 {
			return uint8(best), true // #nosec G115 -- best is a palette index.
		}
		if d == 0 {
			break
		}
	}
	return 0, false
}

func nearIdx(l []uint8, q uint8) bool { return near(l, &cube[q-16]) }

func to256Tint(c RGB) uint8 {
	v := c.Lab()
	if v.Chroma() < 0.012 {
		return To256(c)
	}
	vc, h := v.Chroma(), v.Hue()
	best, bd := -1, math.Inf(1)
	for i := range 216 {
		e := &cube[i]
		if e.grey || hueGapTo(h, e) > 30 || math.Abs(e.lab.L-v.L) > 0.1 || math.Abs(e.c-vc) > 0.04 {
			continue
		}
		if d := dist2(v, e.lab); d < bd {
			best, bd = int(e.idx), d
		}
	}
	if best < 0 {
		return To256(c)
	}
	return uint8(best) // #nosec G115 -- best is a palette index.
}

func norm(s State) State {
	if s&Disabled != 0 {
		s &^= Hover | Pressed
	}
	if s&Selected == 0 {
		s &^= Focused
	}
	return s
}

func parents(s State) []State {
	var p []State
	if s&Pressed != 0 {
		p = append(p, s&^Pressed, s&^Pressed|Hover)
	} else if s&Hover != 0 {
		p = append(p, s&^Hover)
	}
	if s&Selected != 0 {
		p = append(p, s&^(Selected|Focused))
		if s&(Hover|Pressed) == 0 {
			p = append(p, norm(s&^(Selected|Focused)|Hover))
		}
		if s&Focused != 0 {
			p = append(p, s&^Focused)
		}
	}
	return p
}

func (f *Fitted) fitColor(t *Theme) {
	var bg [nGround][nState]RGB
	for g := range nGround {
		for s := range State(nState) {
			bg[g][s] = t.fill(g, norm(s))
		}
	}
	shown := func(c Color) RGB { return f.Shown(c) }
	if f.depth == Color256 {
		var idx [nGround]uint8
		for g := range nGround {
			idx[g] = To256(bg[g][0])
		}
		for _, g := range []Ground{Surface, Raised, Overlay} {
			prev := g - 1
			if g == Surface {
				prev = Canvas
			}
			if nearIdx([]uint8{idx[prev]}, idx[g]) {
				dir := t.dir
				if bg[g][0].Lab().L > bg[prev][0].Lab().L {
					dir = 1
				}
				idx[g] = apart(bg[g][0], []uint8{idx[prev]}, XTerm[idx[prev]].Lab().L, dir)
			}
		}
		if nearIdx([]uint8{idx[Canvas]}, idx[Sunken]) {
			idx[Sunken] = apart(bg[Sunken][0], []uint8{idx[Canvas]}, XTerm[idx[Canvas]].Lab().L, -t.dir)
		}
		for g := range nGround {
			f.fill[g][0].Bg = Indexed(idx[g])
			for s := State(1); s < nState; s++ {
				n := norm(s)
				if n != s {
					continue
				}
				q := To256(bg[g][s])
				if s&Selected != 0 {
					q = to256Tint(bg[g][s])
				}
				var avoid []uint8
				for _, p := range parents(s) {
					avoid = append(avoid, f.fill[g][p].Bg.Index())
				}
				dir := 0.0
				if len(avoid) > 0 {
					dir = 1
					if t.ink.Lab().L < XTerm[avoid[0]].Lab().L {
						dir = -1
					}
				}
				if s&Pressed != 0 && !t.dark && t.raises(bg[g][0]) {
					dir = 1
				}
				if s&Selected != 0 && s != Selected {
					if v, ok := sameFamily(bg[g][s], f.fill[g][Selected].Bg.Index(), avoid, XTerm[avoid[0]].Lab().L, dir); ok {
						q = v
					}
				}
				if nearIdx(avoid, q) {
					q = apart(bg[g][s], avoid, XTerm[avoid[0]].Lab().L, dir)
				}
				f.fill[g][s].Bg = Indexed(q)
			}
			for s := State(1); s < nState; s++ {
				if n := norm(s); n != s {
					f.fill[g][s].Bg = f.fill[g][n].Bg
				}
			}
		}
	} else {
		for g := range nGround {
			for s := range State(nState) {
				f.fill[g][s].Bg = Truecolor(bg[g][s])
			}
		}
	}
	for g := range nGround {
		for s := range State(nState) {
			f.fill[g][s].Bar = s&(Selected|Focused) == Selected|Focused
		}
	}

	inkMemo := map[RGB]Inks{}
	type famKey struct {
		fm Family
		bg RGB
	}
	famMemo := map[famKey]Fam{}
	var solids [nFamily]Color
	var onSolids [nFamily]Color
	for fm := range nFamily {
		s := solid(t.fam[fm])
		solids[fm] = f.col(s)
		on := onSolid(s)
		onSolids[fm] = f.readable(on, shown(solids[fm]), floorText)
	}
	for g := range nGround {
		for s := range State(nState) {
			b := shown(f.fill[g][s].Bg)
			in, ok := inkMemo[b]
			if !ok {
				in = f.inks(b)
				inkMemo[b] = in
			}
			if s&Disabled != 0 {
				in.Fg, in.Muted = in.Faint, in.Faint
			}
			f.ink[g][s] = in
			for fm := range nFamily {
				k := famKey{fm, b}
				v, ok := famMemo[k]
				if !ok {
					v = Fam{Solid: solids[fm], OnSolid: onSolids[fm]}
					tint := Mix(b, t.fam[fm], tintFamily)
					v.Tint = f.col(tint)
					if f.depth == Color256 && v.Tint == f.fill[g][s].Bg {
						v.Tint = Indexed(apart(Mix(b, t.fam[fm], 2*tintFamily), []uint8{v.Tint.Index()}, 0, 0))
					}
					v.Text = Pen{Color: f.readable(t.fam[fm], b, floorText)}
					famMemo[k] = v
				}
				if s&Disabled != 0 {
					v.Text = in.Faint
				}
				f.fam[fm][g][s] = v
			}
		}
	}
	for g := range nGround {
		b := shown(f.fill[g][0].Bg)
		f.lines[g] = Lines{
			Border: f.readable(b, b, 1.4),
			Strong: f.readable(b, b, 3),
			Ring:   f.fam[Accent][g][0].Text.Color,
		}
	}
	sh := t.ground.Lab()
	sh.L = max(0, sh.L-0.06)
	f.shadow = f.col(sh.RGB())
	if f.depth == Color256 && f.shadow == f.fill[Canvas][0].Bg {
		f.shadow = Indexed(apart(sh.RGB(), []uint8{f.shadow.Index()}, XTerm[f.shadow.Index()].Lab().L, -1))
	}
	a := t.fam[Accent].Lab()
	canvas := shown(f.fill[Canvas][0].Bg)
	l := max(a.L, 0.72)
	if t.ground.Lab().L > 0.6 {
		l = min(a.L, 0.55)
	}
	for i := range f.series {
		c := LCh(l, max(a.Chroma(), 0.08), a.Hue()+float64(i)*60).RGB()
		f.series[i] = f.readable(c, canvas, floorFaint)
	}
}

func (f *Fitted) inks(b RGB) Inks {
	x := &f.exact
	if x.on {
		in := Inks{Fg: Pen{Color: Truecolor(f.inkRGB)}}
		in.Muted = Pen{Color: f.readable(Mix(f.inkRGB, b, 0.38), b, floorMuted)}
		if x.hasMuted {
			in.Muted.Color = Truecolor(x.muted)
		}
		in.Faint = Pen{Color: f.readable(Mix(f.inkRGB, b, 0.62), b, floorFaint)}
		if x.hasFaint {
			in.Faint.Color = Truecolor(x.faint)
		}
		return in
	}
	fg := f.readable(f.inkRGB, b, floorFg)
	fgRGB := f.Shown(fg)
	return Inks{
		Fg:    Pen{Color: fg},
		Muted: Pen{Color: f.readable(Mix(fgRGB, b, 0.38), b, floorMuted)},
		Faint: Pen{Color: f.readable(Mix(fgRGB, b, 0.62), b, floorFaint)},
	}
}

var slots = [nFamily]uint8{Accent: 4, Success: 2, Warning: 3, Danger: 1, Info: 4}

var marks = [nFamily]Attr{Success: Bold, Warning: Underline, Danger: Bold | Underline}

func (f *Fitted) fit16(t *Theme, none bool) {
	fam := slots
	fam[Accent] = nearestSlot(t.fam[Accent], &t.ansi)
	if fam[Info] == fam[Accent] {
		fam[Info] = 6
	}
	collide := none
	for a := Success; a < nFamily && !collide; a++ {
		for b := a + 1; b < nFamily; b++ {
			pa, pb := t.ansi[fam[a]].Lab(), t.ansi[fam[b]].Lab()
			if pa.Chroma() < greyChroma || pb.Chroma() < greyChroma || hueGap(pa, pb) < 25 {
				collide = true
				break
			}
		}
	}
	c := func(x Color) Color {
		if none {
			return Default
		}
		return x
	}
	muted := Pen{Color: c(ANSI(8))}
	if none || Contrast(t.ansi[8], t.ground) < floorFaint {
		muted = Pen{Attrs: Faint}
	}
	// A border sits beside text, never behind it, so it needs far less
	// contrast than ink. Grey 8 is often too dim to read as text yet still
	// draws a quiet line. Without it, grey 7 beats the ink colour.
	border := muted.Color
	if !none && border == Default {
		border = ANSI(7)
		if Contrast(t.ansi[8], t.ground) >= floorLine {
			border = ANSI(8)
		}
	}
	for g := range nGround {
		for s := range State(nState) {
			n := norm(s)
			var a Attr
			switch {
			case n&(Pressed|Selected) != 0:
				a = Reverse
				if n&Focused != 0 {
					a |= Bold
				}
			case n&Hover != 0:
				a = Underline
			}
			f.fill[g][s] = Fill{Attrs: a, Bar: n&(Selected|Focused) == Selected|Focused}
			in := Inks{Muted: muted, Faint: muted}
			if a&Reverse != 0 {
				in.Muted, in.Faint = Pen{}, Pen{}
			}
			if s&Disabled != 0 {
				in.Fg = muted
			}
			f.ink[g][s] = in
			for fm := range nFamily {
				slot := fam[fm]
				if slot < 8 && Contrast(t.ansi[slot+8], t.ground) > Contrast(t.ansi[slot], t.ground) && Contrast(t.ansi[slot], t.ground) < floorText {
					slot += 8
				}
				on := uint8(15)
				if Contrast(t.ansi[0], t.ansi[slot]) > Contrast(t.ansi[15], t.ansi[slot]) {
					on = 0
				}
				v := Fam{Solid: c(ANSI(slot)), OnSolid: c(ANSI(on)), Text: Pen{Color: c(ANSI(slot))}}
				if collide {
					v.Text.Attrs = marks[fm]
				}
				if Contrast(t.ansi[slot], t.ground) < floorFaint {
					v.Text = Pen{Attrs: marks[fm]}
					if v.Text.Attrs == 0 {
						v.Text.Attrs = Bold
					}
				}
				if a&Reverse != 0 {
					v.Text.Color = Default
				}
				if s&Disabled != 0 {
					v.Text = muted
				}
				f.fam[fm][g][s] = v
			}
		}
		f.lines[g] = Lines{Border: border, Strong: Default, Ring: c(ANSI(fam[Accent]))}
	}
	f.series[0] = c(ANSI(fam[Accent]))
	i := 1
	for _, s := range [...]uint8{2, 3, 5, 6, 1, 4} {
		if i < len(f.series) && s != fam[Accent]&7 {
			f.series[i] = c(ANSI(s))
			i++
		}
	}
}

func nearestSlot(c RGB, ansi *[16]RGB) uint8 {
	v := c.Lab()
	best, bd := uint8(4), math.Inf(1)
	for _, i := range [...]uint8{1, 2, 3, 4, 5, 6, 9, 10, 11, 12, 13, 14} {
		e := ansi[i].Lab()
		if e.Chroma() < greyChroma {
			continue
		}
		if d := hueDist(v, e); d < bd {
			best, bd = i, d
		}
	}
	return best
}

// Lerp crossfades f into g: t of the way, in OKLab, for a theme change under
// full motion. Two 24-bit themes mix every colour. Any other pair switches at
// the half way point.
func (f *Fitted) Lerp(g *Fitted, t float64) *Fitted {
	if t <= 0 {
		return f
	}
	if t >= 1 || f.depth != TrueColor || g.depth != TrueColor {
		if t < 0.5 {
			return f
		}
		return g
	}
	out := *g
	memo := make(map[[2]Color]Color, 256)
	m := func(a, b Color) Color {
		if a == b {
			return a
		}
		if v, ok := memo[[2]Color{a, b}]; ok {
			return v
		}
		x, okA := a.RGB()
		y, okB := b.RGB()
		v := b
		if okA && okB {
			v = Truecolor(Mix(x, y, t))
		}
		memo[[2]Color{a, b}] = v
		return v
	}
	for gi := range nGround {
		out.lines[gi] = Lines{m(f.lines[gi].Border, g.lines[gi].Border), m(f.lines[gi].Strong, g.lines[gi].Strong), m(f.lines[gi].Ring, g.lines[gi].Ring)}
		for s := range State(nState) {
			out.fill[gi][s].Bg = m(f.fill[gi][s].Bg, g.fill[gi][s].Bg)
			a, b := f.ink[gi][s], g.ink[gi][s]
			out.ink[gi][s].Fg.Color = m(a.Fg.Color, b.Fg.Color)
			out.ink[gi][s].Muted.Color = m(a.Muted.Color, b.Muted.Color)
			out.ink[gi][s].Faint.Color = m(a.Faint.Color, b.Faint.Color)
			for fm := range nFamily {
				x, y := f.fam[fm][gi][s], g.fam[fm][gi][s]
				o := &out.fam[fm][gi][s]
				o.Solid, o.OnSolid, o.Tint = m(x.Solid, y.Solid), m(x.OnSolid, y.OnSolid), m(x.Tint, y.Tint)
				o.Text.Color = m(x.Text.Color, y.Text.Color)
			}
		}
	}
	out.shadow = m(f.shadow, g.shadow)
	for i := range out.series {
		out.series[i] = m(f.series[i], g.series[i])
	}
	out.ground = Mix(f.ground, g.ground, t)
	out.inkRGB = Mix(f.inkRGB, g.inkRGB, t)
	return &out
}
