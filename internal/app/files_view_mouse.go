package app

import (
	"time"

	tea "charm.land/bubbletea/v2"
)

const filesDoubleClick = 400 * time.Millisecond

type filesClickRow struct {
	side      uint64
	dir, name string
	folder    bool
}

func (m *OS) filesCovered() bool {
	stack := m.OverlayStack()
	return len(stack) > 0 && stack[len(stack)-1] != overlayKindFiles
}

// FilesClick acts on a click at x, y on the screen: a footer hint runs, a
// tab goes on screen, the divider is held, a click in a side gives it the
// keys, the machine row opens the machine picker, a crumb goes to its folder, a row takes the cursor, and a second
// click on the cursor row opens it.
func (m *OS) FilesClick(x, y int) tea.Cmd {
	e := &m.explorer
	h, ok := m.filesPartAt(x, y)
	now := time.Now()
	previous := e.clickRow
	e.clickRow = filesClickRow{}
	switch {
	case !ok:
	case h.part == partFilesHint && h.ref < len(e.hints):
		return e.hints[h.ref].run(m)
	case h.part == partFilesCopy:
		return m.filesCopyPress(h.ref)
	case h.part == partFilesSeg:
		m.filesFocusSide(h.ref)
		return nil
	case h.part == partFilesTab:
		m.FilesGoTab(h.ref)
		return nil
	case h.part == partFilesBar || h.part == partFilesShelf || h.part == partFilesHint:
		return nil
	case h.part == partFilesDivider:
		if now.Sub(e.clickAt) < filesDoubleClick && e.clickDiv {
			m.FilesDividerReset()
			e.clickAt, e.clickDiv = time.Time{}, false
			return nil
		}
		e.dividerDrag, e.clickAt, e.clickDiv = true, now, true
		return nil
	}
	e.clickDiv = false
	if !ok || h.own < 0 {
		return nil
	}
	m.filesFocusSide(h.own)
	s := m.filesCur()
	switch h.part {
	case partFilesMachine:
		m.FilesPickMachine()
		return nil
	case partFilesCrumb:
		if h.ref >= len(s.crumbs) || s.crumbs[h.ref].dir == s.Dir {
			return nil
		}
		return m.filesRead(s.crumbs[h.ref].dir, "")
	case partFilesRows:
	default:
		return nil
	}
	at := s.scroll + y - s.rowsTop
	if at >= len(s.rows) {
		return nil
	}
	again := at == s.cursor && now.Sub(e.clickAt) < filesDoubleClick
	s.pick = ""
	s.cursor, e.clickAt = at, now
	e.gen++
	en := s.Entries[s.rows[at]]
	e.clickRow = filesClickRow{side: s.id, dir: s.Dir, name: en.Name, folder: en.Dir}
	if again && previous == e.clickRow {
		e.clickAt = time.Time{}
		return m.FilesOpen()
	}
	m.filesArmDrag(s, x, y, at)
	return nil
}

// FilesMotion moves a held divider. It reports whether it did.
func (m *OS) FilesMotion(x int) bool {
	if !m.explorer.dividerDrag {
		return false
	}
	m.filesDividerAt(x)
	return true
}

// FilesRelease lets go of a held divider.
func (m *OS) FilesRelease() { m.explorer.dividerDrag = false }

const filesWheelRows = 3

// FilesWheel scrolls the rows of the side under x, y three at a time. The
// cursor stays on its row while that row is on screen, and moves onto the
// screen when it is not.
func (m *OS) FilesWheel(x, y int, up bool) {
	e := &m.explorer
	t := m.filesTabCur()
	s := t.cur()
	if i := m.filesSideAt(x, y); i >= 0 {
		s = t.sides[i]
	}
	n := filesWheelRows
	if up {
		n = -n
	}
	last := max(len(s.rows)-s.rowsN, 0)
	s.pick = ""
	s.scroll = max(min(s.scroll+n, last), 0)
	s.cursor = max(min(s.cursor, s.scroll+s.rowsN-1), s.scroll)
	s.cursor = max(min(s.cursor, len(s.rows)-1), 0)
	e.gen++
}
