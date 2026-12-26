package app

import (
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/cellconv"
	kcell "tuios.dev/cell"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/charmbracelet/x/ansi"
)

type quickLookCursor struct {
	line, col int
}

type quickLookDrawnRow struct {
	line, at, col int
}

func (ql *quickLookState) cursorShown() bool {
	r := ql.res
	return ql.open && ql.inside && ql.copy == nil && quickLookText(r) && r.target == ql.target &&
		len(r.lines) > 0 && !ql.quickLookOffMain()
}

// QuickLookCursorShown reports whether the preview shows a text with its
// cursor, where v and V select. Other views keep v for the next view.
func (m *OS) QuickLookCursorShown() bool {
	return m.quickLook.cursorShown() || m.quickLook.mdCursorShown()
}

func (ql *quickLookState) cursorTo(line, col int) { ql.cur = quickLookCursor{line: line, col: col} }

func quickLookCellAt(line string, want int) (col, at int) {
	x := 0
	for i := 0; i < len(line); {
		g, w := ansi.FirstGraphemeCluster(line[i:], ansi.GraphemeWidth)
		if g == "" {
			g = line[i : i+1]
		}
		w = max(w, 1)
		if x+w > want {
			return x, i
		}
		col, at = x, i
		x += w
		i += len(g)
	}
	return col, at
}

func quickLookColOf(line string, at int) int {
	x := 0
	for i := 0; i < min(at, len(line)); {
		g, w := ansi.FirstGraphemeCluster(line[i:], ansi.GraphemeWidth)
		if g == "" {
			g = line[i : i+1]
		}
		x += max(w, 1)
		i += len(g)
	}
	return x
}

func quickLookWrapRowOf(line string, at, width int) int {
	row, from := 0, 0
	for {
		end, _ := quickLookWrapNext(line, from, width)
		if at < end || end >= len(line) || end <= from {
			return row
		}
		row++
		from = end
	}
}

func (ql *quickLookState) cursorCell() (col, at int) {
	r := ql.res
	want := ql.cur.col
	if !ql.wrap && ql.textW > 0 {
		want = min(want, ql.textW-1)
	}
	return quickLookCellAt(r.lines[ql.cur.line], want)
}

func (ql *quickLookState) cursorFollow() {
	r := ql.res
	if !ql.cursorShown() {
		return
	}
	cur := &ql.cur
	cur.line = min(max(cur.line, 0), len(r.lines)-1)
	rows, w := ql.bodyRows, ql.textW
	if rows <= 0 || w <= 0 {
		return
	}
	last := len(r.lines) - rows
	if ql.wrap {
		last = quickLookLastWrapped(r.lines, rows, w)
	}
	ql.scroll = min(ql.scroll, max(last, 0))
	if cur.line < ql.scroll {
		ql.scroll = cur.line
		return
	}
	if !ql.wrap {
		ql.scroll = max(ql.scroll, cur.line-rows+1)
		return
	}
	_, at := ql.cursorCell()
	used := quickLookWrapRowOf(r.lines[cur.line], at, w) + 1
	top := cur.line
	for top > 0 {
		n := quickLookWrapRows(r.lines[top-1], w)
		if used+n > rows {
			break
		}
		used += n
		top--
	}
	ql.scroll = max(ql.scroll, top)
}

func (ql *quickLookState) cursorIntoView(from int) {
	r := ql.res
	cur := &ql.cur
	cur.line = min(max(cur.line, 0), len(r.lines)-1)
	last := min(from+ql.bodyRows-1, len(r.lines)-1)
	if ql.wrap {
		used := 0
		for n := from; n < len(r.lines); n++ {
			used += quickLookWrapRows(r.lines[n], ql.textW)
			if used >= ql.bodyRows {
				last = n
				break
			}
		}
	}
	cur.line = min(max(cur.line, from), last)
}

// QuickLookCursorMove moves the cursor inside a text for a line, column,
// half page, start or end key. It reports false when the text shows no
// cursor, and the key then acts as before.
func (m *OS) QuickLookCursorMove(act string) bool {
	ql := &m.quickLook
	if ql.mdCursorShown() {
		return m.quickLookMDCursorMove(act)
	}
	if !ql.cursorShown() {
		return false
	}
	cur := &ql.cur
	cur.line = min(max(cur.line, 0), len(ql.res.lines)-1)
	switch act {
	case "line_down":
		cur.line++
	case "line_up":
		cur.line--
	case "column_left":
		col, _ := ql.cursorCell()
		cur.col = max(col-1, 0)
	case "column_right":
		col, at := ql.cursorCell()
		line := ql.res.lines[cur.line]
		if at < len(line) {
			g, w := ansi.FirstGraphemeCluster(line[at:], ansi.GraphemeWidth)
			if next := at + max(len(g), 1); next < len(line) && (ql.wrap || col+max(w, 1) < ql.textW) {
				cur.col = col + max(w, 1)
			} else {
				cur.col = col
			}
		}
	case "half_down", "half_up":
		n := m.quickLookPage()
		if act == "half_up" {
			n = -n
		}
		m.QuickLookScroll(n)
		cur.line += n
	case "start":
		m.QuickLookEdge(false)
		ql.cursorTo(0, 0)
	case "end":
		m.QuickLookEdge(true)
		ql.cursorTo(len(ql.res.lines)-1, 0)
	default:
		return false
	}
	ql.cursorFollow()
	return true
}

// QuickLookCursorAt puts the cursor on the text under screen cell x, y, for a
// click. It reports false off the text, or when the text shows no cursor.
func (m *OS) QuickLookCursorAt(x, y int) bool {
	ql := &m.quickLook
	if ql.mdCursorShown() && m.QuickLookCopyOnText(x, y) {
		cx, cy, _, _ := m.QuickLookCopyCell(x, y)
		if row := ql.scroll + cy; cy >= 0 && row < len(ql.mdLines) && !ql.mdPictureRow(row) {
			ql.cur = quickLookCursor{line: row, col: cx}
			ql.mdClampCol()
			return true
		}
		return false
	}
	if !ql.cursorShown() || !m.QuickLookCopyOnText(x, y) {
		return false
	}
	cx, cy, _, _ := m.QuickLookCopyCell(x, y)
	if cy < 0 || cy >= len(ql.drawn) {
		return false
	}
	d := ql.drawn[cy]
	ql.cursorTo(d.line, d.col+cx)
	return true
}

func quickLookMatchCol(line, q string) int {
	hay := line
	if quickLookFold(q) {
		hay = strings.ToLower(line)
	}
	i := strings.Index(hay, q)
	if i < 0 || len(hay) != len(line) {
		return 0
	}
	return quickLookColOf(line, i)
}

func (m *OS) drawQuickLookCursorRow(c *ckCanvas, pal *chromekit.Palette, x, y, w, at, end, col int, last bool) {
	ql := &m.quickLook
	bg := pal.RowSelQuiet
	ground := cellconv.Color(bg)
	c.restyle(x, y, w, 1, func(_ string, s *kcell.Style) { s.Bg = ground })
	ccol, cat := ql.cursorCell()
	if cat < at || cat >= end && !(last && cat >= at) {
		return
	}
	if cx := ccol - col; cx >= 0 && cx < w {
		c.restyle(x+cx, y, 1, 1, markCell(m.marks().cursor))
		ql.caret = quickLookCaret{ok: true, x: x + cx, y: y}
	}
}
