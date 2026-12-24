package composer

// Cursor is where the cursor is, counted in cells from the start.
func (m *Model) Cursor() int { return m.cur }

// Load puts parts in the draft with the cursor at cursor, for a draft that
// Parts read in another process. The draft starts with no undo history.
func (m *Model) Load(parts []Part, cursor int) {
	m.replaceCells(cellsOf(parts), "")
	m.cur = min(max(cursor, 0), len(m.cells))
	*m = *m.Clone()
}
