package layout

import "slices"

// Snap is where a floating pane goes when it is dropped at an edge of the
// region the panes are laid out in: a half, a quarter, or the whole region.
//
// The zones and the rectangles live together so the region a drop is read
// against and the region a snap fills cannot disagree. Every client that
// floats panes (the terminal client and the desktop app) reads them here.
type Snap int

const (
	// NoSnap is a drop away from every edge.
	NoSnap Snap = iota
	// SnapLeft is the left half.
	SnapLeft
	// SnapRight is the right half.
	SnapRight
	// SnapTopLeft is the top-left quarter.
	SnapTopLeft
	// SnapTopRight is the top-right quarter.
	SnapTopRight
	// SnapBottomLeft is the bottom-left quarter.
	SnapBottomLeft
	// SnapBottomRight is the bottom-right quarter.
	SnapBottomRight
	// SnapFullScreen is the whole region.
	SnapFullScreen
	// Unsnap is the centred box a snapped pane returns to.
	Unsnap
)

// SnapEdge is how near an edge of the region, in cells, a drop has to land
// to snap.
const SnapEdge = 5

// SnapZoneAt names the snap a pointer released at (x, y) asks for, or NoSnap.
// region is the box the panes are laid out in, in cells. A corner is a
// quarter, the top edge the whole region, and a side edge a half.
func SnapZoneAt(region Rect, x, y int) Snap {
	atLeft := x <= region.X+SnapEdge
	atRight := x >= region.X+region.W-SnapEdge
	atTop := y <= region.Y+SnapEdge
	atBottom := y >= region.Y+region.H-SnapEdge

	switch {
	case atTop && atLeft:
		return SnapTopLeft
	case atTop && atRight:
		return SnapTopRight
	case atBottom && atLeft:
		return SnapBottomLeft
	case atBottom && atRight:
		return SnapBottomRight
	case atTop:
		return SnapFullScreen
	case atLeft:
		return SnapLeft
	case atRight:
		return SnapRight
	}
	return NoSnap
}

// SnapBounds is the rectangle snap q fills in region. The halves split the
// width with the odd cell on the right, and the quarters split the height
// with the odd row at the bottom. NoSnap and Unsnap are the centred box half
// the region's size.
func SnapBounds(region Rect, q Snap) Rect {
	halfWidth := region.W / 2
	midX := region.X + halfWidth
	halfHeight := region.H / 2

	switch q {
	case SnapLeft:
		return Rect{X: region.X, Y: region.Y, W: halfWidth, H: region.H}
	case SnapRight:
		return Rect{X: midX, Y: region.Y, W: region.W - halfWidth, H: region.H}
	case SnapTopLeft:
		return Rect{X: region.X, Y: region.Y, W: halfWidth, H: halfHeight}
	case SnapTopRight:
		return Rect{X: midX, Y: region.Y, W: halfWidth, H: halfHeight}
	case SnapBottomLeft:
		return Rect{X: region.X, Y: halfHeight + region.Y, W: halfWidth, H: region.H - halfHeight}
	case SnapBottomRight:
		return Rect{X: midX, Y: halfHeight + region.Y, W: halfWidth, H: region.H - halfHeight}
	case SnapFullScreen:
		return region
	default:
		return Rect{X: region.X + region.W/4, Y: region.H/4 + region.Y, W: halfWidth, H: halfHeight}
	}
}

// NewFloat is where a new pane goes with tiling off: half the region in each
// direction, in the middle. Each of the others that already starts there moves
// it a step right and down, so the title of each one shows.
func NewFloat(region Rect, others []Rect) Rect {
	home := SnapBounds(region, Unsnap)
	r := home
	for range 8 {
		i := slices.IndexFunc(others, func(o Rect) bool { return near(o.X-r.X, cascadeX) && near(o.Y-r.Y, cascadeY) })
		if i < 0 {
			return r
		}
		next := IntoView(Rect{X: others[i].X + cascadeX, Y: others[i].Y + cascadeY, W: home.W, H: home.H}, region)
		if next == r {
			break
		}
		r = next
	}
	return home
}

const (
	cascadeX = 4
	cascadeY = 2
)

func near(d, step int) bool { return d < step && -d < step }

// IntoView moves r the least it takes to lie inside region, keeping its
// size, or to start at region's near edge when it is the larger. It is
// where a pane goes when tiling stops and the pane was laid out off the
// screen, as a scrolling strip lays its far columns out.
func IntoView(r, region Rect) Rect {
	r.X = min(max(r.X, region.X), region.X+max(region.W-r.W, 0))
	r.Y = min(max(r.Y, region.Y), region.Y+max(region.H-r.H, 0))
	return r
}

// Reachable moves r the least it takes to keep a part of it in region that a
// pointer can take hold of: its top edge, and reachWidth cells of its width.
// It is where a dragged pane may go, which can hang over the sides and the
// bottom of the region.
func Reachable(r, region Rect) Rect {
	wide := min(reachWidth, r.W, region.W)
	r.X = min(max(r.X, region.X-(r.W-wide)), region.X+region.W-wide)
	r.Y = min(max(r.Y, region.Y), region.Y+max(region.H-reachHeight, 0))
	return r
}

// FitReach is Reachable for a region that shrank: r is also no larger than
// region, unless the region is smaller than the smallest pane.
func FitReach(r, region Rect) Rect {
	r.W = min(r.W, max(region.W, DefaultWindowWidth))
	r.H = min(r.H, max(region.H, DefaultWindowHeight))
	return Reachable(r, region)
}

const (
	reachWidth  = 20
	reachHeight = 3
)
