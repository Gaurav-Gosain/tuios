package tea

import (
	"image"
	"testing"
	"time"

	bt "charm.land/bubbletea/v2"

	"tuios.dev/cell"
	"tuios.dev/ui"
)

func TestPicturesGoAroundAFloatingBox(t *testing.T) {
	h := NewHost(40, 20, theme())
	h.ImageSupport(bt.ImageSupportMsg{Protocol: bt.ImageProtocolKitty, CellWidth: 8, CellHeight: 16})
	pic := image.NewRGBA(image.Rect(0, 0, 10, 10))
	h.Draw(time.Unix(1, 0), func(f *ui.Frame) {
		f.Picture(ui.Picture{Rect: cell.Rect{X: 0, Y: 0, W: 20, H: 10}, Image: pic, Key: "p"})
		f.Float()
		prev := f.Clip(cell.Rect{X: 5, Y: 3, W: 6, H: 2})
		f.Restore(prev)
	})
	v := h.View()
	if len(v.Images) != 4 {
		t.Fatalf("got %d parts, want 4 around the box", len(v.Images))
	}
	cover := image.Rect(5, 3, 11, 5)
	area := 0
	for _, im := range v.Images {
		if im.Clip.Overlaps(cover) {
			t.Fatalf("part %v shows under the box", *im.Clip)
		}
		if im.Width != 20 || im.Height != 10 || im.Key != "p" {
			t.Fatalf("part %+v lost the box", im)
		}
		area += im.Clip.Dx() * im.Clip.Dy()
	}
	if area != 20*10-6*2 {
		t.Fatalf("parts cover %d cells, want %d", area, 20*10-6*2)
	}
}

func TestCellsHostPlacesNoPictures(t *testing.T) {
	h := NewHost(10, 5, theme())
	h.ImageSupport(bt.ImageSupportMsg{Protocol: bt.ImageProtocolHalfBlocks})
	h.Draw(time.Unix(1, 0), func(f *ui.Frame) {
		if f.Picture(ui.Picture{Rect: cell.Rect{W: 4, H: 2}, Image: image.NewRGBA(image.Rect(0, 0, 1, 1))}) {
			t.Fatal("a cells host took a picture")
		}
	})
	if n := len(h.View().Images); n != 0 {
		t.Fatalf("%d images in the view", n)
	}
}
