//go:build ghostty

package vt

import (
	"math/rand"
	"testing"
)

// TestGhosttyRowStampRandomWrites holds the libghostty backend to the stamp
// contract of the pure emulator: no row changes under an unchanged stamp,
// across screen switches and resizes.
func TestGhosttyRowStampRandomWrites(t *testing.T) {
	for seed := range int64(8) {
		g := NewGhosttyTerminal(9, 6)
		randomWritesOn(t, g, rand.New(rand.NewSource(seed)), stampPieces)
		_ = g.Close()
	}
}

// TestGhosttyRowCellsMatchCellAt checks that RowCells hands out the cells
// CellAt does on the libghostty backend.
func TestGhosttyRowCellsMatchCellAt(t *testing.T) {
	g := NewGhosttyTerminal(8, 3)
	defer g.Close()
	_, _ = g.Write([]byte("\x1b[32mab\x1b[m\xe4\xb8\x96\x1b[?1049h\x1b[2;1Hon alt"))
	for y := range g.Height() {
		row := g.RowCells(y)
		for x := range g.Width() {
			c := g.CellAt(x, y)
			if row == nil {
				if c != nil && c.Content != "" && c.Content != " " {
					t.Errorf("row %d: RowCells is nil but cell %d holds %q", y, x, c.Content)
				}
				continue
			}
			if !c.Equal(&row[x]) {
				t.Errorf("cell %d,%d: RowCells %+v, CellAt %+v", x, y, row[x], *c)
			}
		}
	}
}
