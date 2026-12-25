// Package anchor places floating things (menus, tooltips, popovers) next to
// the rect they belong to. Every candidate side and alignment is scored by
// what it would cover, and the cheapest wins: a menu does not hide the text
// the user is reading, and a tooltip is never drawn under the pointer.
package anchor

import "tuios.dev/cell"

// Side is where the floating box sits relative to its anchor.
type Side uint8

const (
	Below Side = iota
	Above
	Right
	Left
)

// Align is how the box lines up with the anchor along the side.
type Align uint8

const (
	// Start lines up the left (or top) edges.
	Start Align = iota
	// Center centres the box on the anchor.
	Center
	// End lines up the right (or bottom) edges.
	End
)

// Place is one candidate: a side and an alignment.
type Place struct {
	Side  Side
	Align Align
}

// Menu is the preference order for a dropdown or context menu.
var Menu = []Place{{Below, Start}, {Above, Start}, {Below, End}, {Above, End}, {Right, Start}, {Left, Start}}

// Submenu is the preference order for a submenu beside its parent row.
var Submenu = []Place{{Right, Start}, {Left, Start}, {Right, End}, {Left, End}}

// Tip is the preference order for a tooltip.
var Tip = []Place{{Above, Center}, {Below, Center}, {Above, Start}, {Below, Start}, {Right, Center}, {Left, Center}}

// Costs of covering one cell. A hidden glyph hides text; a hidden painted
// cell hides a fill. Both double over a clickable region.
const (
	CostGlyph   = 4
	CostPainted = 1
	// CostOff is the price of a cell that does not fit inside the bounds.
	CostOff = 64
	// CostStep is added per step down the preference list.
	CostStep = 1
)

// Plane reports what covering a cell would hide. A nil Plane makes every
// cell free, so the preference order alone decides.
type Plane interface {
	Cost(x, y int) int
}

// None is a plane where every cell is free.
type None struct{}

// Cost is always 0.
func (None) Cost(x, y int) int { return 0 }

// Spec is one placement problem.
type Spec struct {
	// Anchor is the rect the box belongs to: a button, a row, a cell.
	Anchor cell.Rect
	// W and H are the size of the box, shadow included.
	W, H int
	// Bounds is where the box may go, usually the screen.
	Bounds cell.Rect
	// Prefer lists the candidates, best first. Nil means Menu.
	Prefer []Place
	// Gap is the space between the anchor and the box, in cells.
	Gap int
	// Avoid is a rect the box must never cover, such as the pointer cell.
	Avoid cell.Rect
}

// Fit returns the cheapest rect for the box and the place it came from. A
// box that fits nowhere is moved inside Bounds, keeping its preferred side.
// Fit does not allocate.
func Fit[P Plane](s Spec, p P) (cell.Rect, Place) {
	pref := s.Prefer
	if pref == nil {
		pref = Menu
	}
	best, bestCost := cell.Rect{}, -1
	var bestPlace Place
	if cp, ok := any(p).(Cells); ok {
		for i, pl := range pref {
			r := s.rect(pl)
			c := i*CostStep + cellsCost(s, r, cp, bestCost-i*CostStep)
			if bestCost < 0 || c < bestCost {
				best, bestCost, bestPlace = r, c, pl
			}
		}
		return clampInto(best, s.Bounds), bestPlace
	}
	for i, pl := range pref {
		r := s.rect(pl)
		c := i*CostStep + cost(s, r, p)
		if bestCost < 0 || c < bestCost {
			best, bestCost, bestPlace = r, c, pl
		}
	}
	return clampInto(best, s.Bounds), bestPlace
}

func (s Spec) rect(pl Place) cell.Rect {
	a := s.Anchor
	r := cell.Rect{W: s.W, H: s.H}
	switch pl.Side {
	case Below:
		r.Y = a.Y + a.H + s.Gap
	case Above:
		r.Y = a.Y - s.Gap - s.H
	case Right:
		r.X = a.X + a.W + s.Gap
	case Left:
		r.X = a.X - s.Gap - s.W
	}
	if pl.Side == Below || pl.Side == Above {
		r.X = align(a.X, a.W, s.W, pl.Align)
	} else {
		r.Y = align(a.Y, a.H, s.H, pl.Align)
	}
	return r
}

func align(at, span, size int, al Align) int {
	switch al {
	case Center:
		return at + (span-size)/2
	case End:
		return at + span - size
	}
	return at
}

func cellsCost(s Spec, r cell.Rect, p Cells, limit int) int {
	in := r.Intersect(s.Bounds)
	c := (r.W*r.H - max(in.W, 0)*max(in.H, 0)) * CostOff
	if !s.Avoid.Empty() && !r.Intersect(s.Avoid).Empty() {
		c += 1 << 20
	}
	r = clampInto(r, s.Bounds)
	if !s.Anchor.Empty() && !r.Intersect(s.Anchor).Empty() {
		c += 1 << 16
	}
	if p.Buf == nil || (limit >= 0 && c >= limit) {
		return c
	}
	r = r.Intersect(cell.Rect{W: p.Buf.W, H: p.Buf.H})
	if r.Empty() {
		return c
	}
	if p.Clickable == nil {
		for y := r.Y; y < r.Y+r.H; y++ {
			row := p.Buf.Row(y)[r.X : r.X+r.W]
			for i := range row {
				ce := row[i]
				if (ce.Rune != ' ' || ce.Flags != 0) && ce.Rune != 0 {
					c += CostGlyph
				} else if ce.Style != 0 {
					c += CostPainted
				}
			}
			if limit >= 0 && c >= limit {
				return c
			}
		}
		return c
	}
	click := p.Clickable
	for y := r.Y; y < r.Y+r.H; y++ {
		row := p.Buf.Row(y)[r.X : r.X+r.W]
		for i := range row {
			ce := row[i]
			n := 0
			if (ce.Rune != ' ' || ce.Flags != 0) && ce.Rune != 0 {
				n = CostGlyph
			} else if ce.Style != 0 {
				n = CostPainted
			}
			if n > 0 {
				if click(r.X+i, y) {
					n *= 2
				}
				c += n
			}
		}
		if limit >= 0 && c >= limit {
			return c
		}
	}
	return c
}

func cost[P Plane](s Spec, r cell.Rect, p P) int {
	in := r.Intersect(s.Bounds)
	c := (r.W*r.H - max(in.W, 0)*max(in.H, 0)) * CostOff
	if !s.Avoid.Empty() && !r.Intersect(s.Avoid).Empty() {
		c += 1 << 20
	}
	r = clampInto(r, s.Bounds)
	if !s.Anchor.Empty() && !r.Intersect(s.Anchor).Empty() {
		c += 1 << 16
	}
	for y := r.Y; y < r.Y+r.H; y++ {
		for x := r.X; x < r.X+r.W; x++ {
			c += p.Cost(x, y)
		}
	}
	return c
}

func clampInto(r, b cell.Rect) cell.Rect {
	if b.Empty() {
		return r
	}
	if r.X+r.W > b.X+b.W {
		r.X = b.X + b.W - r.W
	}
	if r.Y+r.H > b.Y+b.H {
		r.Y = b.Y + b.H - r.H
	}
	r.X = max(r.X, b.X)
	r.Y = max(r.Y, b.Y)
	return r
}

// Cells is a Plane over a drawn buffer: a cell with a glyph costs CostGlyph,
// a blank cell with a style costs CostPainted, and Clickable doubles both.
type Cells struct {
	Buf *cell.Buffer
	// Clickable reports a cell under a clickable region. It may be nil.
	Clickable func(x, y int) bool
}

// Cost implements Plane.
func (c Cells) Cost(x, y int) int {
	if c.Buf == nil || x < 0 || y < 0 || x >= c.Buf.W || y >= c.Buf.H {
		return 0
	}
	ce := c.Buf.At(x, y)
	n := 0
	switch {
	case !ce.IsBlank() && ce.Rune != 0:
		n = CostGlyph
	case ce.Style != 0:
		n = CostPainted
	}
	if n > 0 && c.Clickable != nil && c.Clickable(x, y) {
		n *= 2
	}
	return n
}
