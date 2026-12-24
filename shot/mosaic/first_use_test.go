package mosaic

import (
	"image"
	"image/color"
	"sync"
	"testing"
	"unicode/utf8"
)

func TestMosaicConcurrentFirstUse(t *testing.T) {
	img := Indexed{
		Width: 2, Height: 4,
		Pix:     []uint16{1, 2, 2, 1, 1, 2, 1, 1},
		Palette: []color.RGBA{{A: 255}, {R: 255, G: 255, B: 255, A: 255}},
	}
	type result struct {
		cell  Cell
		score float64
	}
	var results [12]result
	start := make(chan struct{})
	var group sync.WaitGroup
	for i := range results {
		group.Go(func() {
			<-start
			mode := [...]Colors{TrueColor, XTerm256, ANSI16}[i%3]
			cells := Encode(img, 2, 4, 1, 1, Octant, mode)
			glyph, _ := utf8.DecodeRuneInString(cells[0].Glyph)
			if _, _, _, ok := Shape(glyph); mode != ANSI16 && !ok {
				t.Errorf("unknown octant glyph %q", glyph)
			}
			results[i] = result{cells[0], Fidelity(img, 2, 4, 1, image.Rect(0, 0, 1, 1), cells)}
		})
	}
	close(start)
	group.Wait()
	for i, got := range results {
		if got != results[i%3] {
			t.Errorf("concurrent encode %d gave %+v, want %+v", i, got, results[i%3])
		}
	}
}
