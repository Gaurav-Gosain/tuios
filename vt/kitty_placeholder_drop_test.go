package vt

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi/kitty"
)

// A host without placeholders gets the image placed at the cell of its
// top-left placeholder. A read can end inside a cell, between its row mark and
// its column mark, and the first half then looks like a cell that starts a
// row. Taken for the top-left cell, it placed the image there, after the real
// one, and the host showed it at that column instead.
func TestDroppedPlaceholderSplitReadPlacesAtTheFirstCell(t *testing.T) {
	const cols = 6
	var row strings.Builder
	row.WriteString("\x1b[38;2;0;0;7m")
	for c := range cols {
		row.WriteRune(kitty.Placeholder)
		row.WriteRune(kitty.Diacritic(0))
		row.WriteRune(kitty.Diacritic(c))
	}
	data := "\x1b[3;3H" + row.String()
	// Cut between the row mark and the column mark of the fourth cell.
	cell := string(kitty.Placeholder) + string(kitty.Diacritic(0))
	cut := strings.Index(data, cell+string(kitty.Diacritic(3))) + len(cell)

	for _, split := range []bool{false, true} {
		e := NewEmulator(40, 10)
		var at [][2]int
		e.SetKittyPassthroughFunc(func(cmd *KittyCommand, _ []byte) {
			if cmd.Placeholder {
				at = append(at, [2]int{cmd.CellX, cmd.CellY})
			}
		})
		if split {
			_, _ = e.Write([]byte(data[:cut]))
			_, _ = e.Write([]byte(data[cut:]))
		} else {
			_, _ = e.Write([]byte(data))
		}
		if len(at) == 0 || at[len(at)-1] != [2]int{2, 2} {
			t.Errorf("split=%v: placed at %v, want the last placement at the first cell (2, 2)", split, at)
		}
	}
}
