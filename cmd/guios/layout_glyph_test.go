package main

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/ui"
)

func columns(n int) []tillyTile {
	tiles := make([]tillyTile, n)
	for i := range tiles {
		tiles[i].r = frac{x: float64(i) / float64(n), y: 0, w: 1 / float64(n), h: 1}
	}
	return tiles
}

// A session of many panes made a 16 px glyph of hairlines, or of nothing
// where the tiles were thinner than the gap between them.
func TestLayoutGlyphFallsBackToAGridWhenTilesAreTooThin(t *testing.T) {
	r := ui.Rect{W: 16, H: 16}
	if glyphTooFine(columns(3), r, 1.5) {
		t.Error("3 columns in 16 px drew as a grid, want their layout")
	}
	if !glyphTooFine(columns(14), r, 1.5) {
		t.Error("14 columns in 16 px drew their layout, want the grid")
	}
}
