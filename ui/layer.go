package ui

import (
	"tuios.dev/cell"
	"tuios.dev/ui/token"
)

// Layer marks a rect before a part draws something that fades as a whole,
// such as a dialog or a toast. Blend then mixes what was drawn since with
// what was under it, fills and lips included.
type Layer struct {
	r  cell.Rect
	at int
}

// Layer keeps the cells under r, for Blend. The cells live in the frame
// until the next Begin.
func (f *Frame) Layer(r cell.Rect) Layer {
	r = r.Intersect(f.Rect())
	l := Layer{r: r, at: len(f.under)}
	for y := r.Y; y < r.Y+r.H; y++ {
		f.under = append(f.under, f.Buf.Row(y)[r.X:r.X+r.W]...)
	}
	return l
}

const blendSteps = 32

type blendKey struct {
	was, now uint16
	k, mode  uint8
}

const (
	blendColour = iota
	blendNewCross
	blendOldCross
	blendSame
)

const crossAt = blendSteps / 4

// Blend shows what was drawn in l since Layer at opacity alpha over what
// was under it: alpha 1 leaves the new cells, 0 puts the old ones back.
// Backgrounds mix over the whole range. A cell that keeps its glyph, such
// as page text under a scrim, keeps it at every alpha and mixes its ink.
// Other glyphs never mix: below one quarter every cell shows its old glyph,
// and from one quarter every cell shows its new glyph. Ink fades from full
// to half toward the switch. So the text of the two layers is never
// spliced together, the text under an opening layer leaves in its first
// frame, and at no alpha is the layer blank. At 16 colours and below nothing can mix, so the new
// cells show from alpha one half.
func (f *Frame) Blend(l Layer, alpha float64) {
	k := int(alpha*blendSteps + 0.5)
	if k >= blendSteps || l.r.Empty() || l.at+l.r.W*l.r.H > len(f.under) {
		return
	}
	k = max(k, 0)
	under := f.under[l.at : l.at+l.r.W*l.r.H]
	flat := f.Flat()
	if f.theme != f.Theme || f.gen != f.Buf.Tab.Gen() {
		f.sync()
	}
	i := 0
	for y := l.r.Y; y < l.r.Y+l.r.H; y++ {
		row := f.Buf.Row(y)[l.r.X : l.r.X+l.r.W]
		for x := range row {
			was, now := under[i], row[x]
			i++
			if was == now {
				continue
			}
			if flat || k == 0 {
				if 2*k < blendSteps {
					row[x] = was
				}
				continue
			}
			mode := uint8(blendColour)
			switch {
			case was.Rune == now.Rune && was.Width == now.Width && was.Flags == now.Flags:
				if !blank(now) {
					mode = blendSame
				}
			case k >= crossAt:
				if !blank(now) {
					mode = blendNewCross
				}
			default:
				if !blank(was) {
					mode = blendOldCross
				}
				now.Rune, now.Width, now.Flags = was.Rune, was.Width, was.Flags
			}
			now.Style = f.blendStyle(blendKey{was: was.Style, now: row[x].Style, k: uint8(k), mode: mode})
			row[x] = now
		}
		f.Buf.Touch(y)
	}
}

func (f *Frame) blendStyle(key blendKey) uint16 {
	if id, ok := f.blends[key]; ok {
		return id
	}
	if f.blends == nil {
		f.blends = map[blendKey]uint16{}
	}
	tab := f.Buf.Tab
	o, n := tab.StyleOf(key.was), tab.StyleOf(key.now)
	a := float64(key.k) / blendSteps
	bg := token.Mix(f.shown(o.Bg, f.ground), f.shown(n.Bg, f.ground), a)
	out := n
	var src cell.Style
	var s float64
	switch key.mode {
	case blendColour:
		src, s = n, a
	case blendNewCross:
		src, s = n, 0.5+0.5*float64(int(key.k)-crossAt)/float64(blendSteps-crossAt)
	case blendOldCross:
		src, s = o, 0.5+0.5*float64(crossAt-int(key.k))/crossAt
	}
	switch key.mode {
	case blendSame:
		if 2*int(key.k) < blendSteps {
			out = o
		}
	case blendNewCross, blendOldCross:
		out = src
	}
	switch key.mode {
	case blendSame:
		out.Fg = f.out(token.Mix(f.shown(o.Fg, f.inkRGB), f.shown(n.Fg, f.inkRGB), a))
	case blendColour:
		out.Fg = f.out(token.Mix(bg, f.shown(src.Fg, f.inkRGB), s))
	default:
		out.Fg = f.out(lift(bg, f.shown(src.Fg, f.inkRGB), f.shown(src.Bg, f.ground), s))
	}
	if o.Bg == cell.Default && n.Bg == cell.Default {
		out.Bg = cell.Default
	} else {
		out.Bg = f.out(bg)
	}
	if out.Underline != 0 {
		out.Ul = out.Fg
	}
	id := tab.Style(out)
	f.blends[key] = id
	return id
}

func lift(bg, fg, ground token.RGB, s float64) token.RGB {
	ch := func(b, f, g uint8) uint8 {
		v := float64(b) + s*(float64(f)-float64(g))
		return uint8(min(max(v, 0), 255) + 0.5)
	}
	return token.RGB{R: ch(bg.R, fg.R, ground.R), G: ch(bg.G, fg.G, ground.G), B: ch(bg.B, fg.B, ground.B)}
}

func blank(c cell.Cell) bool { return (c.Rune == ' ' || c.Rune == 0) && c.Flags == 0 && c.Width == 1 }
