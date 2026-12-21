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
	s = min(s, b.top())
	if s <= b.FitScale()*1.001 {
		z.Scale, z.X, z.Y = 0, 0, 0
		return false
	}
	old, x, y := b.Now(z)
	was := b.View(old, x, y)
	px, py := was.SrcX+ax/old, was.SrcY+ay/old
	next := b.View(s, 0, 0)
	ax += float64((was.X - next.X) * b.CellW)
	ay += float64((was.Y - next.Y) * b.CellH)
	z.Scale = s
	v := b.View(s, px-ax/s, py-ay/s)
	z.X, z.Y = v.SrcX, v.SrcY
	return true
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
