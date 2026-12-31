package layout

import "image"

// PiPCorner is a place the picture-in-picture view goes.
type PiPCorner int

// The places of the picture-in-picture view.
const (
	PiPBottomRight PiPCorner = iota
	PiPBottomLeft
	PiPTopRight
	PiPTopLeft
	PiPTopCenter
	PiPBottomCenter
)

// PiPMargin is how many cells the picture-in-picture view keeps from the edge
// of the pane area.
const PiPMargin = 1

var pipCorners = map[string]PiPCorner{
	"bottom-right": PiPBottomRight, "bottom-left": PiPBottomLeft,
	"top-right": PiPTopRight, "top-left": PiPTopLeft,
	"top-center": PiPTopCenter, "bottom-center": PiPBottomCenter,
}

// PiPCornerNamed is the place a pip.corner value names, the bottom right for
// an unknown one.
func PiPCornerNamed(name string) PiPCorner { return pipCorners[name] }

func pipOrder(preferred PiPCorner) []PiPCorner {
	switch preferred {
	case PiPBottomCenter:
		return []PiPCorner{PiPBottomCenter, PiPTopCenter, PiPBottomRight, PiPBottomLeft, PiPTopRight, PiPTopLeft}
	case PiPTopCenter:
		return []PiPCorner{PiPTopCenter, PiPBottomCenter, PiPTopRight, PiPTopLeft, PiPBottomRight, PiPBottomLeft}
	}
	mirrorX := map[PiPCorner]PiPCorner{PiPBottomRight: PiPBottomLeft, PiPBottomLeft: PiPBottomRight, PiPTopRight: PiPTopLeft, PiPTopLeft: PiPTopRight}
	mirrorY := map[PiPCorner]PiPCorner{PiPBottomRight: PiPTopRight, PiPBottomLeft: PiPTopLeft, PiPTopRight: PiPBottomRight, PiPTopLeft: PiPBottomLeft}
	return []PiPCorner{preferred, mirrorX[preferred], mirrorY[preferred], mirrorY[mirrorX[preferred]]}
}

// PiPBox is the box of a view of size cells in the corner c of region, made
// smaller to fit. It is false when the region has no room for least.
func PiPBox(region image.Rectangle, size, least image.Point, c PiPCorner) (image.Rectangle, bool) {
	w := min(size.X, region.Dx()-2*PiPMargin)
	h := min(size.Y, region.Dy()-2*PiPMargin)
	if w < least.X || h < least.Y {
		return image.Rectangle{}, false
	}
	x := region.Max.X - PiPMargin - w
	y := region.Max.Y - PiPMargin - h
	switch c {
	case PiPBottomLeft, PiPTopLeft:
		x = region.Min.X + PiPMargin
	case PiPTopCenter, PiPBottomCenter:
		x = region.Min.X + (region.Dx()-w)/2
	}
	if c == PiPTopRight || c == PiPTopLeft || c == PiPTopCenter {
		y = region.Min.Y + PiPMargin
	}
	return image.Rect(x, y, x+w, y+h), true
}

// PlacePiP is the corner for the view: the current one while it leaves clear
// uncovered, else the first other one from preferred that does. It is false,
// with the current corner, when none does.
func PlacePiP(region image.Rectangle, size, least image.Point, current, preferred PiPCorner, clear image.Rectangle) (PiPCorner, bool) {
	holds := func(c PiPCorner) bool {
		box, ok := PiPBox(region, size, least, c)
		return !ok || box.Overlaps(clear)
	}
	if !holds(current) {
		return current, true
	}
	for _, c := range pipOrder(preferred) {
		if c != current && !holds(c) {
			return c, true
		}
	}
	return current, false
}

// PiPScreen is what the picture-in-picture view follows of a pane's screen.
type PiPScreen struct {
	// Size is the screen in cells, and Cursor the cursor's cell on it.
	Size, Cursor image.Point
	// CursorHidden is true while the program hides the cursor.
	CursorHidden bool
	// LastRow is the last row with something on it, or a row above the
	// cursor when there is nothing below the cursor.
	LastRow int
}

// Tail is the rows, from start through end, that end where the screen's text
// does.
func (p PiPScreen) Tail(rows int) (start, end int) {
	if rows <= 0 || p.Size.X <= 0 || p.Size.Y <= 0 {
		return 0, -1
	}
	end = max(min(p.Cursor.Y, p.Size.Y-1), p.LastRow, min(rows, p.Size.Y)-1)
	return max(0, end-rows+1), end
}

// Follow is the first column and row a view of cols by rows shows: the end of
// the text with the cursor in it. last is what the view showed before, when
// placed, which it keeps while the cursor stays in it.
func (p PiPScreen) Follow(cols, rows int, last image.Point, placed bool) image.Point {
	start, _ := p.Tail(rows)
	sw, sh := p.Size.X, p.Size.Y
	if p.CursorHidden {
		if !placed {
			return image.Pt(0, start)
		}
		return image.Pt(max(0, min(last.X, sw-cols)), max(0, min(last.Y, sh-rows)))
	}
	cy, cx := max(0, min(p.Cursor.Y, sh-1)), max(0, min(p.Cursor.X, sw-1))
	in := func(pos, first, n int) bool { return pos >= first && pos < first+n }
	follow := func(pos, n, total, last int) int {
		first := pos - n/2
		if placed {
			first = last
			if pos < last {
				first = pos
			} else if pos >= last+n {
				first = pos - n + 1
			}
		}
		return max(0, min(first, total-n))
	}
	var at image.Point
	switch {
	case placed && in(cy, last.Y, rows) && last.Y+rows <= max(sh, rows):
		at.Y = last.Y
	case in(cy, start, rows):
		at.Y = start
	default:
		at.Y = follow(cy, rows, sh, last.Y)
	}
	if !in(cx, 0, cols) {
		placed = true
		at.X = follow(cx, cols, sw, last.X)
	}
	return at
}
