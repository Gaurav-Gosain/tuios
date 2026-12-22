package kit

import (
	"image"
	"math"
	"strconv"
)

// ZoomCropUnit is the scale of ZoomView.Crop. A crop names a part of the
// picture in units of 1/ZoomCropUnit of its width and height, so the same
// crop fits a copy of the picture at any resolution.
const ZoomCropUnit = 1 << 20

// Zoom steps.
const (
	// ZoomMax is the largest scale when ZoomBox.Max is zero: eight screen
	// pixels to one picture pixel.
	ZoomMax = 8.0
	// ZoomWheel is the change of one wheel step.
	ZoomWheel = 1.25
	// ZoomStep is the change of one zoom key.
	ZoomStep = 1.5
)

// Zoom is how far a picture is zoomed in its box and which part is in view.
// The zero value is the fit: the whole picture, as large as the box holds.
// ZoomBox moves it; a Zoom keeps no box of its own, so a resize keeps the
// zoom and the point in view.
type Zoom struct {
	// Scale is screen pixels per picture pixel. Zero is the fit.
	Scale float64
	// X and Y are the top left of the view, in picture pixels.
	X, Y float64

	drag         bool
	dragX, dragY int
	fromX, fromY float64
}

// Zoomed reports whether the picture is zoomed past the fit.
func (z *Zoom) Zoomed() bool { return z.Scale > 0 }

// Dragging reports whether a drag that pans the picture is under way.
func (z *Zoom) Dragging() bool { return z.drag }

// Reset goes back to the fit and ends a drag.
func (z *Zoom) Reset() { *z = Zoom{} }

// ZoomBox is the room a picture zooms in: the picture's size, the cells it
// may take and the size of a cell.
type ZoomBox struct {
	// PicW and PicH are the picture's size in pixels.
	PicW, PicH float64
	// Cols and Rows are the cells the picture may take.
	Cols, Rows int
	// CellW and CellH are the size of a cell in pixels.
	CellW, CellH int
	// Fit is the scale of the fit. Zero means the largest scale at which the
	// whole picture fits in Cols by Rows.
	Fit float64
	// Max is the largest scale. Zero means ZoomMax.
	Max float64
}

// ZoomView is the part of the picture in view and the cells it takes.
type ZoomView struct {
	// X, Y, Cols and Rows are the cells the view takes, from the top left of
	// the box.
	X, Y, Cols, Rows int
	// Crop is the part of the picture in view, in ZoomCropUnit.
	Crop image.Rectangle
	// SrcX, SrcY, SrcW and SrcH are the part in view in picture pixels.
	SrcX, SrcY, SrcW, SrcH float64
}

// FitScale is the scale of the fit.
func (b ZoomBox) FitScale() float64 {
	if b.Fit > 0 {
		return b.Fit
	}
	if b.PicW <= 0 || b.PicH <= 0 || b.Cols <= 0 || b.Rows <= 0 {
		return 0
	}
	return min(float64(b.Cols*b.CellW)/b.PicW, float64(b.Rows*b.CellH)/b.PicH)
}

// FillScale is the scale at which the picture covers the whole box.
func (b ZoomBox) FillScale() float64 {
	if b.PicW <= 0 || b.PicH <= 0 {
		return 0
	}
	return min(max(float64(b.Cols*b.CellW)/b.PicW, float64(b.Rows*b.CellH)/b.PicH), b.top())
}

func (b ZoomBox) top() float64 {
	if b.Max > 0 {
		return b.Max
	}
	return ZoomMax
}

// Ok reports whether the box can show the picture.
func (b ZoomBox) Ok() bool { return b.FitScale() > 0 }

// Now is the scale and the view's top left of z: the fit's when z is at
// the fit.
func (b ZoomBox) Now(z *Zoom) (s, x, y float64) {
	if z.Scale <= 0 {
		return b.FitScale(), 0, 0
	}
	return z.Scale, z.X, z.Y
}

func zoomSpan(pic float64, room, cell int, s float64) (cells int, span float64) {
	if px := pic * s; px <= float64(room*cell) {
		return max(min(int(px/float64(cell)+0.5), room), 1), pic
	}
	return room, float64(room*cell) / s
}

// View is the view at scale s with its top left at x, y in picture
// pixels, moved back inside the picture.
func (b ZoomBox) View(s, x, y float64) ZoomView {
	var v ZoomView
	cols, sw := zoomSpan(b.PicW, b.Cols, b.CellW, s)
	rows, sh := zoomSpan(b.PicH, b.Rows, b.CellH, s)
	x = max(min(x, b.PicW-sw), 0)
	y = max(min(y, b.PicH-sh), 0)
	v.Cols, v.Rows = cols, rows
	v.X, v.Y = (b.Cols-cols)/2, (b.Rows-rows)/2
	v.SrcX, v.SrcY, v.SrcW, v.SrcH = x, y, sw, sh
	u := float64(ZoomCropUnit)
	v.Crop = image.Rect(int(x/b.PicW*u+0.5), int(y/b.PicH*u+0.5), int((x+sw)/b.PicW*u+0.5), int((y+sh)/b.PicH*u+0.5))
	return v
}

// ViewOf is the view of z.
func (b ZoomBox) ViewOf(z *Zoom) ZoomView {
	s, x, y := b.Now(z)
	return b.View(s, x, y)
}

// ZoomTo zooms z to scale s and keeps the picture point under ax, ay where
// it is. ax and ay are screen pixels from the top left of the view. A scale
// at or below the fit goes back to the fit, and ZoomTo reports false.
func (b ZoomBox) ZoomTo(z *Zoom, s, ax, ay float64) bool {
	v := b.ViewOf(z)
	return b.ZoomAt(z, s, float64(v.X*b.CellW)+ax, float64(v.Y*b.CellH)+ay)
}

// ZoomAt is ZoomTo with bx and by in screen pixels from the top left of the
// box. A point beside the picture counts as the nearest edge of it.
func (b ZoomBox) ZoomAt(z *Zoom, s, bx, by float64) bool {
	return b.zoomFrom(z, b.posOf(z), s, bx, by)
}

type zoomPos struct{ s, x, y float64 }

func (b ZoomBox) posOf(z *Zoom) zoomPos {
	s, x, y := b.Now(z)
	v := b.View(s, x, y)
	ox, oy := b.edge(s)
	return zoomPos{s, ox - v.SrcX*s, oy - v.SrcY*s}
}

func (b ZoomBox) zoomFrom(z *Zoom, p zoomPos, s, bx, by float64) bool {
	s = min(s, b.top())
	if s <= b.FitScale()*1.001 {
		z.Scale, z.X, z.Y = 0, 0, 0
		return false
	}
	nx, ny := b.edge(s)
	px, py := max(min((bx-p.x)/p.s, b.PicW), 0), max(min((by-p.y)/p.s, b.PicH), 0)
	bx, by = p.x+px*p.s, p.y+py*p.s
	v := b.View(s, px-(bx-nx)/s, py-(by-ny)/s)
	z.Scale, z.X, z.Y = s, v.SrcX, v.SrcY
	return true
}

func (p zoomPos) to(q zoomPos, s float64) zoomPos {
	if p.s == q.s {
		return q
	}
	t := (s - p.s) / (q.s - p.s)
	return zoomPos{s, p.x + (q.x-p.x)*t, p.y + (q.y-p.y)*t}
}

func (p zoomPos) still(q zoomPos) (bx, by float64) {
	t := p.s / (p.s - q.s)
	return p.x + (q.x-p.x)*t, p.y + (q.y-p.y)*t
}

func (b ZoomBox) seen(p zoomPos) (x0, y0, x1, y1 float64) {
	return max(-p.x/p.s, 0), max(-p.y/p.s, 0),
		min((float64(b.Cols*b.CellW)-p.x)/p.s, b.PicW), min((float64(b.Rows*b.CellH)-p.y)/p.s, b.PicH)
}

func (b ZoomBox) edge(s float64) (x, y float64) {
	return max(float64(b.Cols*b.CellW)-b.PicW*s, 0) / 2, max(float64(b.Rows*b.CellH)-b.PicH*s, 0) / 2
}

// ZoomCopy is a copy of the picture, or of a part of it, that a terminal
// holds.
type ZoomCopy struct {
	// X, Y, SpanW and SpanH are the part of the picture in the copy, in
	// picture pixels. A zero SpanW is the whole picture.
	X, Y, SpanW, SpanH float64
	// W and H are the size of that part in the copy, in the copy's pixels.
	W, H int
	// Margin is the transparent pixels on each side of it.
	Margin int
}

// ZoomPlace is where a zoomed picture goes on a host that shows pixels.
type ZoomPlace struct {
	// X, Y, Cols and Rows are the cells it takes, from the top left of the
	// box.
	X, Y, Cols, Rows int
	// Src is the part of the copy, margin included, that fills them.
	Src image.Rectangle
}

// RepeatEdge copies the outer pixels of r one pixel outward. Some terminals
// smooth a scaled picture over the edge of its source rectangle, so a copy
// with a clear margin needs this to keep the edges of the picture sharp.
func RepeatEdge(img *image.RGBA, r image.Rectangle) {
	r = r.Intersect(img.Rect)
	if r.Empty() {
		return
	}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		if r.Min.X > img.Rect.Min.X {
			i := img.PixOffset(r.Min.X, y)
			copy(img.Pix[i-4:i], img.Pix[i:i+4])
		}
		if r.Max.X < img.Rect.Max.X {
			i := img.PixOffset(r.Max.X-1, y)
			copy(img.Pix[i+4:i+8], img.Pix[i:i+4])
		}
	}
	x0, x1 := max(r.Min.X-1, img.Rect.Min.X), min(r.Max.X+1, img.Rect.Max.X)
	row := func(to, from int) {
		copy(img.Pix[img.PixOffset(x0, to):][:(x1-x0)*4], img.Pix[img.PixOffset(x0, from):][:(x1-x0)*4])
	}
	if r.Min.Y > img.Rect.Min.Y {
		row(r.Min.Y-1, r.Min.Y)
	}
	if r.Max.Y < img.Rect.Max.Y {
		row(r.Max.Y, r.Max.Y-1)
	}
}

// Place is the cells that show z and the part of c that fills them. The
// scale and the position are exact to one pixel of c: they do not snap to
// cells. bx and by are the point that matters most, such as the pointer, in
// screen pixels from the top left of the box: the rounding to whole pixels
// of c is smallest there.
//
// A picture smaller than the box has edges inside a cell. The margin of c
// fills the rest of that cell. A copy whose margin is too small loses the
// part of the picture in its edge cells.
func (b ZoomBox) Place(z *Zoom, c ZoomCopy, bx, by float64) ZoomPlace {
	return b.placeAt(b.posOf(z), c, bx, by)
}

func (b ZoomBox) placeAt(p zoomPos, c ZoomCopy, bx, by float64) ZoomPlace {
	if c.SpanW <= 0 || c.SpanH <= 0 {
		c.X, c.Y, c.SpanW, c.SpanH = 0, 0, b.PicW, b.PicH
	}
	x0, x1, sx0, sx1 := placeAxis(b.Cols, b.CellW, p.s, p.x, b.PicW, c.X, c.SpanW, c.W, c.Margin, bx)
	y0, y1, sy0, sy1 := placeAxis(b.Rows, b.CellH, p.s, p.y, b.PicH, c.Y, c.SpanH, c.H, c.Margin, by)
	return ZoomPlace{X: x0, Y: y0, Cols: x1 - x0, Rows: y1 - y0, Src: image.Rect(sx0, sy0, sx1, sy1)}
}

func placeAxis(room, cell int, s, org, pic, part, span float64, n, margin int, at float64) (c0, c1, p0, p1 int) {
	const eps = 1e-6
	k := float64(n) / span
	size := n + 2*margin
	src := func(c int) float64 { return float64(margin) + k*((float64(c*cell)-org)/s-part) }
	lo, hi := max(org/float64(cell), 0), min((org+pic*s)/float64(cell), float64(room))
	c0, c1 = max(int(math.Floor(lo+eps)), 0), min(int(math.Ceil(hi-eps)), room)
	if src(c0) < -0.5 {
		c0 = int(math.Ceil(lo - eps))
	}
	if src(c1) > float64(size)+0.5 {
		c1 = int(math.Floor(hi + eps))
	}
	if c1 <= c0 {
		c0 = min(max(int((lo+hi)/2), 0), max(room-1, 0))
		c1 = c0 + 1
	}
	e0, e1 := src(c0), src(c1)
	t := min(max((at-float64(c0*cell))/float64((c1-c0)*cell), 0), 1)
	best := math.Inf(1)
	for _, i := range [2]float64{math.Floor(e0), math.Ceil(e0)} {
		for _, j := range [2]float64{math.Floor(e1), math.Ceil(e1)} {
			a, z := min(max(i, 0), float64(size-1)), min(max(j, 1), float64(size))
			if z <= a {
				z = a + 1
			}
			da, dz := a-e0, z-e1
			if cost := math.Abs((1-t)*da+t*dz) + (math.Abs(da)+math.Abs(dz))/8; cost < best {
				best, p0, p1 = cost, int(a), int(z)
			}
		}
	}
	return c0, c1, p0, p1
}

// Center is the middle of the view of z, in screen pixels from the view's
// top left: the anchor of a zoom key.
func (b ZoomBox) Center(z *Zoom) (ax, ay float64) {
	v := b.ViewOf(z)
	return float64(v.Cols*b.CellW) / 2, float64(v.Rows*b.CellH) / 2
}

// Step zooms one key step in or out around the middle of the view.
func (b ZoomBox) Step(z *Zoom, in bool) bool {
	s, _, _ := b.Now(z)
	ax, ay := b.Center(z)
	if in {
		return b.ZoomTo(z, s*ZoomStep, ax, ay)
	}
	return b.ZoomTo(z, s/ZoomStep, ax, ay)
}

// Wheel zooms one wheel step in or out around ax, ay.
func (b ZoomBox) Wheel(z *Zoom, ax, ay float64, in bool) bool {
	s, _, _ := b.Now(z)
	if in {
		return b.ZoomTo(z, s*ZoomWheel, ax, ay)
	}
	return b.ZoomTo(z, s/ZoomWheel, ax, ay)
}

// Pan moves the view of a zoomed picture by dx, dy screen pixels. It
// reports false at the fit.
func (b ZoomBox) Pan(z *Zoom, dx, dy float64) bool {
	if z.Scale <= 0 {
		return false
	}
	v := b.View(z.Scale, z.X+dx/z.Scale, z.Y+dy/z.Scale)
	z.X, z.Y = v.SrcX, v.SrcY
	return true
}

// Press starts a drag at cell x, y.
func (z *Zoom) Press(x, y int) {
	z.drag, z.dragX, z.dragY, z.fromX, z.fromY = true, x, y, z.X, z.Y
}

// Release ends a drag.
func (z *Zoom) Release() { z.drag = false }

// DragTo moves the view so the picture point under the press follows the
// pointer to cell x, y.
func (b ZoomBox) DragTo(z *Zoom, x, y int) {
	if !z.drag || z.Scale <= 0 {
		return
	}
	dx := float64((x-z.dragX)*b.CellW) / z.Scale
	dy := float64((y-z.dragY)*b.CellH) / z.Scale
	v := b.View(z.Scale, z.fromX-dx, z.fromY-dy)
	z.X, z.Y = v.SrcX, v.SrcY
}

// ZoomPercent is scale s as a percent of the picture's own size: 100 at one
// screen pixel to one picture pixel.
func ZoomPercent(s float64) string {
	return strconv.Itoa(int(math.Round(s*100))) + "%"
}
