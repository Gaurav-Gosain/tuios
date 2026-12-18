package kit

import (
	"math"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/motion"
	"tuios.dev/ui/token"
)

var (
	skeletonFill  = ui.DefineSlot("skeleton", ui.Spec{Bg: ui.Step, Fg: ui.Faint})
	skeletonShine = ui.DefineSlot("skeleton.shine", ui.Spec{Bg: ui.Border, Fg: ui.Faint})
	skeletonCap   = ui.DefineSlot("skeleton.cap", ui.Spec{Bg: ui.Fill, Fg: ui.Step})
)

const (
	shimmerPeriod = 3200 * time.Millisecond
	shimmerSweep  = 1600 * time.Millisecond
	shimmerFrame  = 80 * time.Millisecond
	shimmerBand   = 14
)

// Skeleton draws a placeholder block in r while content loads. A one-row
// block gets round caps. A light band sweeps across every skeleton on the
// screen in step, then rests as long before the next pass. It asks the
// clock for frames only while it draws, and only while the band crosses
// it: between passes it sleeps until the band comes back. With less than
// full motion, and at 16 colours, it stays still.
func Skeleton(f *ui.Frame, r cell.Rect) {
	r = r.Intersect(f.ClipRect())
	if r.Empty() {
		return
	}
	if f.Flat() {
		st := f.Style(skeletonCap, 0)
		for y := r.Y; y < r.Y+r.H; y++ {
			for x := r.X; x < r.X+r.W; x++ {
				f.Set(x, y, '░', st)
			}
		}
		return
	}
	tab := f.Buf.Tab
	base := tab.StyleOf(f.Style(skeletonFill, 0))
	capSt := tab.StyleOf(f.Style(skeletonCap, 0))
	caps := r.H == 1 && r.W >= 4 && f.Glyph.CapL != ' '
	still := f.Motion != motion.Full
	shine := tab.StyleOf(f.Style(skeletonShine, 0)).Bg
	def := f.Theme.Shown(f.Theme.Fill(token.Canvas, 0).Bg)
	span := float64(f.Buf.W + 2*shimmerBand)
	in := time.Duration(f.Now.UnixMilli()) * time.Millisecond % shimmerPeriod
	center := -2.0 * shimmerBand
	if !still && in < shimmerSweep {
		center = float64(in)/float64(shimmerSweep)*span - shimmerBand
	}
	for x := r.X; x < r.X+r.W; x++ {
		c := base.Bg
		if !still {
			if t := 1 - math.Abs(float64(x)-center)/shimmerBand; t > 0 {
				c = blend(f, base.Bg, shine, 0.5-0.5*math.Cos(math.Pi*t), def)
			}
		}
		edge := caps && (x == r.X || x == r.X+r.W-1)
		if edge {
			s := capSt
			s.Fg = c
			g := f.Glyph.CapL
			if x != r.X {
				g = f.Glyph.CapR
			}
			f.Set(x, r.Y, g, tab.Style(s))
			continue
		}
		s := base
		s.Bg = c
		id := tab.Style(s)
		for y := r.Y; y < r.Y+r.H; y++ {
			f.Set(x, y, ' ', id)
		}
	}
	if still {
		return
	}
	from := time.Duration(float64(r.X) / span * float64(shimmerSweep))
	to := time.Duration(float64(r.X+r.W+2*shimmerBand) / span * float64(shimmerSweep))
	switch {
	case in < from:
		f.Wake(f.Now.Add(from - in))
		return
	case in > to:
		f.Wake(f.Now.Add(shimmerPeriod - in + from))
		return
	}
	step := shimmerFrame
	if f.Clock.Unfocused {
		step *= 4
	}
	f.Wake(f.Now.Add(step))
}
