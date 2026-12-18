//go:build ghostty

package vt

import uv "github.com/charmbracelet/ultraviolet"

// RowStamp returns the stamp of row y of the active screen, read from the
// shadow grid the render state keeps fresh. A renderer that keeps the stamp
// it drew a row at can skip the row while the stamp holds, as on the pure
// emulator.
func (t *GhosttyTerminal) RowStamp(y int) RowStamp {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.syncLocked()
	return t.bufs[t.active].rowStamp(y)
}

// RowCells returns row y of the active screen as cells, for reading only, as
// CellAt hands out its cells. It returns nil for a row nothing has printed
// on, which reads as blank cells.
func (t *GhosttyTerminal) RowCells(y int) uv.Line {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.syncLocked()
	return t.bufs[t.active].rowCells(y)
}
