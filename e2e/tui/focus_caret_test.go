package tuie2e

import (
	"fmt"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestPaletteParksCursorOnSelectedRow: with the command palette open, the
// host terminal's cursor stays hidden and sits on the selected row, and it
// moves when the selection moves. A screen reader in the host terminal reads
// the line under the cursor, so this is what lets it read the selected row.
// Negative control: return nil from focusCaret.
func TestPaletteParksCursorOnSelectedRow(t *testing.T) {
	term := attachClient(t)
	if err := term.SendKeys(legacyCtrlP); err != nil {
		t.Fatal(err)
	}
	waitPaletteOpen(t, term, "after ctrl+p")
	first := waitCursorOnMark(t, term, -1, "palette open")
	if err := term.SendKeys(tuitest.Down); err != nil {
		t.Fatal(err)
	}
	waitCursorOnMark(t, term, first, "after down")
}

func waitCursorOnMark(t *testing.T, term *tuitest.Terminal, not int, what string) int {
	t.Helper()
	row := -1
	waitUntil(t, what+": the host cursor hidden on the selected row", uiTimeout, func() (bool, string) {
		s := term.Screen()
		col, at, visible := s.Cursor()
		_, mark, found := textCell(s, "›")
		row = at
		return found && mark != not && at == mark && !visible,
			fmt.Sprintf("cursor (%d,%d) visible=%v, selected row %d (found=%v)\n%s", col, at, visible, mark, found, term.Snapshot())
	})
	return row
}
