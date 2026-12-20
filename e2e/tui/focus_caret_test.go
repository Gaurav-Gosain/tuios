package tuie2e

import (
	"testing"
	"time"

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
	deadline := time.Now().Add(uiTimeout)
	var col, row, mark int
	var visible, found bool
	for time.Now().Before(deadline) {
		s := term.Screen()
		col, row, visible = s.Cursor()
		_, mark, found = textCell(s, "›")
		if found && mark != not && row == mark && !visible {
			return row
		}
		time.Sleep(80 * time.Millisecond)
	}
	t.Fatalf("%s: the host cursor is at (%d,%d) visible=%v, want it hidden on the selected row %d (found=%v)\n%s",
		what, col, row, visible, mark, found, term.Snapshot())
	return -1
}
