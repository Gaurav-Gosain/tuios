package ui

import (
	"image"

	"tuios.dev/cell"
)

// Graphics says how the host shows a picture.
type Graphics uint8

const (
	// GraphicsCells is a host that shows cells only. A part draws a picture
	// as block glyphs in the cells.
	GraphicsCells Graphics = iota
	// GraphicsPixels is a host that shows the pictures a part places with
	// Frame.Picture in pixels, with kitty graphics, sixel or iTerm2 images.
	GraphicsPixels
)

// Fit is how a picture fills its box.
type Fit uint8

const (
	// FitContain shows the whole picture, centred, at its aspect ratio.
	FitContain Fit = iota
	// FitCover fills the box at the picture's aspect ratio and cuts what
	// sticks out.
	FitCover
	// FitStretch fills the box and ignores the aspect ratio.
	FitStretch
)

// Picture is a picture a part placed in a draw, for a host that shows
// pixels.
type Picture struct {
	// Rect is the box, in cells. Clip is the part of it on screen: the box
	// cut to the clip of the part that placed it.
	Rect, Clip cell.Rect
	Image      image.Image
	// Src is the part of Image that fills Rect, in pixels from Image's top
	// left. Empty is all of it. A host with kitty graphics sends Image once
	// and then moves Src over it, so a zoom or a pan sends no pixels. Fit is
	// not used with Src.
	Src image.Rectangle
	// Else is other copies of the same pixels, best first, for a host that
	// sends Image and does not have it in the terminal yet. The host shows
	// the first of them that it has. Else is read only when Src is set.
	Else []PictureCopy
	// Key names the pixels: pictures with one key show the same pixels, so
	// the host sends them to the terminal once.
	Key string
	Fit Fit
	// Layer is the frame's layer when the picture was placed. A box on a
	// later layer covers it.
	Layer int
}

// PictureCopy is a copy of a Picture at another size.
type PictureCopy struct {
	Image image.Image
	Key   string
	Src   image.Rectangle
}

// Resident is something a part holds only while it is on screen, such as a
// decoded picture.
type Resident interface {
	Release()
}

// Picture places p for a host that shows pixels, cut to the current clip.
// It reports false, and places nothing, when the host shows cells only or
// nothing of the box is on screen. The part draws the box's cells either
// way: the host shows the picture over them.
func (f *Frame) Picture(p Picture) bool {
	if f.Graphics != GraphicsPixels || p.Image == nil {
		return false
	}
	clip := p.Rect.Intersect(f.clip)
	if !p.Clip.Empty() {
		clip = clip.Intersect(p.Clip)
	}
	if clip.Empty() {
		return false
	}
	p.Clip, p.Layer = clip, f.layer
	f.pictures = append(f.pictures, p)
	return true
}

// Pictures is the pictures placed in this draw, in order.
func (f *Frame) Pictures() []Picture { return f.pictures }

// CellSize is the size of a cell in pixels: CellW and CellH, or 10 by 20
// when the host does not know.
func (f *Frame) CellSize() (w, h int) {
	if f.CellW > 0 && f.CellH > 0 {
		return f.CellW, f.CellH
	}
	return 10, 20
}

// Keep marks r as on screen in this draw. When a draw ends without a Keep
// of something the draw before it kept, End releases it. A part keeps what
// it holds each time it draws, and lets go of it once it is off screen.
func (f *Frame) Keep(r Resident) {
	if r == nil {
		return
	}
	if f.kept == nil {
		f.kept = make(map[Resident]uint64)
	}
	f.kept[r] = f.seq
}

func (f *Frame) sweep() {
	for r, seq := range f.kept {
		if seq != f.seq {
			delete(f.kept, r)
			r.Release()
		}
	}
}
