package vt

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi/kitty"
)

// A host without placeholders gets the image placed at the cell of its
// top-left placeholder. A read can end inside a cell: after the placeholder
// rune, or between its row mark and its column mark. The first part then
// looks like a cell that starts a row. Taken for the top-left cell, it placed
// the image there, after the real one, and the host showed it at that column
// instead. Each split point in the row is tried.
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

	for cut := 0; cut < len(data); cut++ {
		e := NewEmulator(40, 10)
		var at [][2]int
		e.SetKittyPassthroughFunc(func(cmd *KittyCommand, _ []byte) {
			if cmd.Placeholder {
				at = append(at, [2]int{cmd.CellX, cmd.CellY})
			}
		})
		_, _ = e.Write([]byte(data[:cut]))
		_, _ = e.Write([]byte(data[cut:]))
		if len(at) == 0 {
			t.Errorf("cut at byte %d: the image was never placed", cut)
			continue
		}
		for _, p := range at {
			if p != [2]int{2, 2} {
				t.Errorf("cut at byte %d: placed at %v, want every placement at the first cell (2, 2)", cut, at)
				break
			}
		}
	}
}
