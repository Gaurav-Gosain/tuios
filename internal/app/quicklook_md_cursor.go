package app

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/cellconv"
	kcell "tuios.dev/cell"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
)

func (ql *quickLookState) mdCursorShown() bool {
	r := ql.res
	return ql.open && ql.inside && ql.copy == nil && r != nil && r.kind == "markdown" && r.target == ql.target &&
		len(ql.mdLines) > 0 && !ql.quickLookOffMain()
}

func (ql *quickLookState) mdPictureRow(i int) bool {
	return i >= 0 && i < len(ql.mdLines) && strings.HasPrefix(ql.mdLines[i].hit, "qimg:")
}

func (ql *quickLookState) mdColumn(i, want, dir int) int {
	if i < 0 || i >= len(ql.mdLines) || ql.textW <= 0 {
		return 0
	}
	cells := ckCopyOf(ql.look, ql.mdLines[i:i+1], nil, ql.textW)[0].cells
	last := len(cells) - 1
	for last > 0 && (cells[last].Content == " " || cells[last].Content == "") {
		last--
	}
	lead := func(col int) int {
		for col > 0 && cells[col].Width == 0 {
			col--
		}
		return col
	}
	col := lead(min(max(want, 0), last))
	if dir < 0 {
		return lead(max(col-1, 0))
	}
	if dir > 0 {
		return min(col+max(cells[col].Width, 1), last)
	}
	return col
}

func (ql *quickLookState) mdLand(row, dir int) int {
	n := len(ql.mdLines)
	row = min(max(row, 0), n-1)
	if dir < 0 {
		dir = -1
	} else {
		dir = 1
	}
	for _, d := range []int{dir, -dir} {
		for i := row; i >= 0 && i < n; i += d {
			if !ql.mdPictureRow(i) {
				return i
			}
		}
	}
	return row
}

func (ql *quickLookState) mdClampCol() {
	ql.cur.col = ql.mdColumn(ql.cur.line, ql.cur.col, 0)
}

func (ql *quickLookState) mdFollow() {
	rows := ql.bodyRows
	if rows <= 0 {
		return
	}
	if ql.cur.line < ql.scroll {
		ql.scroll = ql.cur.line
	}
	if ql.cur.line >= ql.scroll+rows {
		ql.scroll = ql.cur.line - rows + 1
	}
	ql.scroll = max(min(ql.scroll, len(ql.mdLines)-rows), 0)
}

func (ql *quickLookState) mdIntoView(from, rows int) {
	last := min(from+rows, len(ql.mdLines)) - 1
	if last < from {
		return
	}
	row := min(max(ql.cur.line, from), last)
	dir := 1
	if ql.cur.line > last {
		dir = -1
	}
	row = ql.mdLand(row, dir)
	if row < from || row > last {
		return
	}
	ql.cur.line = row
}

func (m *OS) quickLookMDCursorMove(act string) bool {
	ql := &m.quickLook
	cur := &ql.cur
	n := len(ql.mdLines)
	cur.line = min(max(cur.line, 0), n-1)
	switch act {
	case "line_down":
		cur.line = ql.mdLand(cur.line+1, 1)
	case "line_up":
		cur.line = ql.mdLand(cur.line-1, -1)
	case "column_left":
		cur.col = ql.mdColumn(cur.line, cur.col, -1)
	case "column_right":
		cur.col = ql.mdColumn(cur.line, cur.col, 1)
	case "half_down", "half_up":
		step := max(ql.bodyRows/2, 1)
		if act == "half_up" {
			step = -step
		}
		ql.scroll = max(min(ql.scroll+step, n-ql.bodyRows), 0)
		cur.line = ql.mdLand(cur.line+step, step)
	case "start":
		ql.cur = quickLookCursor{line: ql.mdLand(0, 1)}
	case "end":
		ql.cur = quickLookCursor{line: ql.mdLand(n-1, -1)}
	default:
		return false
	}
	ql.mdFollow()
	return true
}

func (m *OS) drawQuickLookMDCursor(c *ckCanvas, pal *chromekit.Palette, x, top, from, rows, w int) {
	ql := &m.quickLook
	ql.mdIntoView(from, rows)
	y := ql.cur.line - from
	if y < 0 || y >= rows || ql.mdPictureRow(ql.cur.line) {
		return
	}
	ground := cellconv.Color(pal.RowSelQuiet)
	c.restyle(x, top+y, w, 1, func(_ string, s *kcell.Style) { s.Bg = ground })
	col := ql.mdColumn(ql.cur.line, ql.cur.col, 0)
	c.restyle(x+col, top+y, 1, 1, markCell(m.marks().cursor))
	ql.caret = quickLookCaret{ok: true, x: x + col, y: top + y}
}

type quickLookCaret struct {
	ok   bool
	x, y int
}

func (m *OS) quickLookCaretCursor() *tea.Cursor {
	ql := &m.quickLook
	if !ql.open || !ql.inside || m.quickLookCovered() || m.ContextMenu != nil {
		return nil
	}
	x, y := 0, 0
	switch q := ql.copy; {
	case q != nil && !q.cm.Implicit && q.res == ql.res:
		if q.cm.CursorY < 0 || q.cm.CursorY >= q.h {
			return nil
		}
		x, y = q.x0+q.cm.CursorX, q.y0+q.cm.CursorY
	case ql.caret.ok && (ql.cursorShown() || ql.mdCursorShown()):
		x, y = ql.caret.x, ql.caret.y
	default:
		return nil
	}
	return tea.NewCursor(ql.box.X0+1+x, ql.box.Y0+1+y)
}
