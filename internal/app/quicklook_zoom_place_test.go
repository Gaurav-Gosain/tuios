package app

import (
	"math"
	"testing"

	"tuios.dev/ui/kit"
)

// TestQuickLookZoomHoldsThePointer wheels a picture in and out in quick look
// with the pointer on its middle row, and maps the pointer through each
// placement. It must stay on one picture point, also while the picture is
// smaller than the panel and its edges are inside a cell.
//
// NEGATIVE CONTROL: with place giving the whole cells of view and a crop
// rounded out, the second step moves the picture 16.9 px at the pointer.
func TestQuickLookZoomHoldsThePointer(t *testing.T) {
	g := quickLookZoomGeom{kit.ZoomBox{Cols: 104, Rows: 36, CellW: 10, CellH: 22, PicW: 2400, PicH: 1350, Max: kit.ZoomMax}}
	pic := &previewPicture{w: 2400, h: 1350, margin: 60}
	var z picZoom
	bx, by := 735.0, 396.0
	point := func() (x, y, s float64) {
		v := g.place(&z, pic)
		sx := float64(v.cols*g.CellW) / float64(v.crop.Dx())
		sy := float64(v.rows*g.CellH) / float64(v.crop.Dy())
		return float64(v.crop.Min.X-pic.margin) + (bx-float64((v.x-1)*g.CellW))/sx,
			float64(v.crop.Min.Y-pic.margin) + (by-float64((v.y-1)*g.CellH))/sy, sx
	}
	px, py, _ := point()
	for i := range 12 {
		if !g.wheel(&z, bx, by, i < 7) {
			t.Fatalf("step %d went back to the fit", i)
		}
		x, y, s := point()
		if d := math.Hypot(x-px, y-py) * s; d > 3 {
			t.Fatalf("ASSERTION: step %d of the wheel, at scale %.2f, moved the picture %.1f px at the pointer", i+1, s, d)
		}
	}
}
