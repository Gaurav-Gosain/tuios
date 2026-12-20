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

// blendSteps is how finely Blend takes alpha. Each step keeps its own
// styles, so a fade has blendSteps+1 distinct frames.
const blendSteps = 32

type blendKey struct {
	was, now uint16
	k, mode  uint8
}

const (
	blendColour = iota
	blendNew
	blendOld
	blendNewCross
	blendOldCross
)

// Blend shows what was drawn in l since Layer at opacity alpha over what
// was under it: alpha 1 leaves the new cells, 0 puts the old ones back.
// Backgrounds mix, and a glyph fades toward the mixed background. Where
// both have a glyph, the old one fades out over the first half and the new
// one in over the second. At 16 colours and below nothing can mix, so the
// new cells show from alpha one half.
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
			whole := was.Width != 1 || now.Width != 1 || (was.Flags|now.Flags)&^cell.FlagCluster != 0
			mode := uint8(blendColour)
			oldHas, newHas := !blank(was), !blank(now)
			switch {
			case whole:
				mode = blendNew
				if 2*k < blendSteps {
					mode = blendOld
				}
			case newHas && oldHas && 2*k >= blendSteps:
				mode = blendNewCross
			case newHas && oldHas:
				mode = blendOldCross
			case newHas:
				mode = blendNew
			case oldHas:
				mode = blendOld
			}
			if mode == blendOld || mode == blendOldCross {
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
	case blendNew, blendColour:
		src, s = n, a
	case blendOld:
		src, s = o, 1-a
	case blendNewCross:
		src, s = n, 2*a-1
	case blendOldCross:
		src, s = o, 1-2*a
	}
	if key.mode != blendColour {
		out = src
	}
	out.Fg = f.out(token.Mix(bg, f.shown(src.Fg, f.inkRGB), s))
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

func blank(c cell.Cell) bool { return (c.Rune == ' ' || c.Rune == 0) && c.Flags == 0 && c.Width == 1 }
