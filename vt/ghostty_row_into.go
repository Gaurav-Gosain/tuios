//go:build ghostty

package vt

import kcell "tuios.dev/cell"

// RowInto writes row y of the active screen into dst as cells whose ids are
// in tab, as on the pure emulator.
func (t *GhosttyTerminal) RowInto(dst []kcell.Cell, y int, tab *kcell.Table, m *RowMap) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.syncLocked()
	return t.bufs[t.active].rowInto(dst, y, tab, m)
}
