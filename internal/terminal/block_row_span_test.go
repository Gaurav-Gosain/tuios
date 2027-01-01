package terminal

import (
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
)

// TestBlockRowSpanWithOneReusedCell reads a row of "a文b" through a reader that
// returns the same pointer for each column.
func TestBlockRowSpanWithOneReusedCell(t *testing.T) {
	row := []uv.Cell{{Content: "a", Width: 1}, {Content: "文", Width: 2}, {}, {Content: "b", Width: 1}}
	var scratch uv.Cell
	read := func(x int) *uv.Cell {
		if x < 0 || x >= len(row) {
			return nil
		}
		scratch = row[x]
		return &scratch
	}
	for _, c := range []struct{ left, right, lo, hi int }{{2, 3, 1, 3}, {0, 1, 0, 2}, {1, 1, 1, 2}, {3, 3, 3, 3}, {2, 9, 1, 9}} {
		if lo, hi := BlockRowSpan(c.left, c.right, read); lo != c.lo || hi != c.hi {
			t.Errorf("columns %d to %d cover %d to %d, want %d to %d", c.left, c.right, lo, hi, c.lo, c.hi)
		}
	}
}
