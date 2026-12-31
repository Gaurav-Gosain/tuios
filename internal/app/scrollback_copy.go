package app

import (
	"image/color"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/scrollback"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

type scrollbackCopy struct {
	*quickLookCopy
	of     *scrollback.Browser
	text   string
	styled []string
	avail  int
	canvas *ckCanvas
}

type browserGeom struct {
	innerW, innerH int
	paneH          int
	leftW, rightW  int
}

const (
	browserTextTop  = 5
	browserTextLeft = 6
)

func (m *OS) browserGeometry(browser *scrollback.Browser) (browserGeom, bool) {
	w, h := m.GetRenderWidth(), m.GetRenderHeight()
	if w < 30 || h < 10 {
		return browserGeom{}, false
	}
	g := browserGeom{innerW: w - 6, innerH: h - 4}
	if g.innerW < 20 || g.innerH < 6 {
		return browserGeom{}, false
	}
	g.paneH = max(g.innerH-4, 1)
	_, widest := browser.List(lipgloss.Width)
	g.leftW = browserListWidth(widest, g.innerW)
	g.rightW = g.innerW - g.leftW - 3
	if g.rightW < 8 {
		g.rightW = 8
		g.leftW = g.innerW - g.rightW - 3
	}
	return g, true
}

func (m *OS) scrollbackCopyBuild() *scrollbackCopy {
	b := m.ScrollbackBrowser
	if b == nil {
		return nil
	}
	text := b.SelectedText()
	g, ok := m.browserGeometry(b)
	avail := g.paneH - 1
	if text == "" || !ok || avail < 1 {
		return nil
	}
	lines := strings.Split(text, "\n")
	q := &scrollbackCopy{quickLookCopy: newQuickLookCopy(lines, g.rightW, avail, false), of: b, text: text, avail: avail}
	if len(q.rows) > avail {
		q.h = max(avail-1, 1)
	}
	q.h = min(q.h, len(q.rows))
	q.x0, q.y0 = g.leftW+browserTextLeft, browserTextTop
	if s := b.SelectedStyledText(); s != "" && s != text {
		if styled := strings.Split(s, "\n"); len(styled) == len(lines) {
			q.styled = styled
		}
	}
	return q
}

func (q *scrollbackCopy) place(row, x int) {
	row = max(min(row, len(q.rows)-1), 0)
	q.SetScrollOffset(q.ScrollbackLen() - row)
	q.cm = terminal.CopyMode{Active: true, State: terminal.CopyModeNormal, ScrollOffset: q.offset}
	q.cm.CursorY = row - q.top()
	q.cm.CursorX = max(min(x, q.w-1), 0)
}

func (q *scrollbackCopy) rowAt(line, at int) (row, x int) {
	for i, r := range q.rows {
		if r.line != line || at >= r.end && r.more {
			continue
		}
		return i, quickLookColOf(q.lines[line][r.at:], max(at-r.at, 0))
	}
	return 0, 0
}

func (m *OS) scrollbackPreviewOf(b *scrollback.Browser) *scrollbackCopy {
	g, ok := m.browserGeometry(b)
	if q := m.scrollbackPreview; q != nil && ok && q.of == b && q.w == g.rightW && q.avail == g.paneH-1 && q.text == b.SelectedText() {
		q.x0 = g.leftW + browserTextLeft
		return q
	}
	m.scrollbackPreview = m.scrollbackCopyBuild()
	return m.scrollbackPreview
}

func (m *OS) scrollbackCopyOn() *scrollbackCopy {
	q, b := m.scrollbackCopy, m.ScrollbackBrowser
	if q == nil || b == nil || !m.ShowScrollbackBrowser || !b.OutputMode || q.of != b {
		return nil
	}
	return q
}

// ScrollbackCopyStart starts copy mode over the output the scrollback browser
// shows, with the cursor on the first row in view. It is the copy mode a pane
// has, over the rows of the output wrapped to the view. It reports false when
// the selected entry has no text.
func (m *OS) ScrollbackCopyStart() bool {
	b := m.ScrollbackBrowser
	if b == nil || !m.ShowScrollbackBrowser {
		return false
	}
	q := m.scrollbackCopyBuild()
	if q == nil {
		return false
	}
	q.place(min(b.PreviewScroll, q.ScrollbackLen()), 0)
	m.scrollbackCopy, m.scrollbackMouse = q, CopyMouseGesture{}
	b.OutputMode = true
	return true
}

// ScrollbackCopy is copy mode's state and the grid it moves over, or nil and
// nil when the scrollback browser is not in its output view.
func (m *OS) ScrollbackCopy() (*terminal.CopyMode, terminal.CopyGrid) {
	q := m.scrollbackCopyOn()
	if q == nil {
		return nil, nil
	}
	return &q.cm, q
}

// ScrollbackCopyEnd ends copy mode over the output and goes back to the list.
// The preview stays on the row copy mode had at the top.
func (m *OS) ScrollbackCopyEnd() {
	b := m.ScrollbackBrowser
	if q := m.scrollbackCopy; q != nil && b != nil && q.of == b {
		b.PreviewScroll = max(q.top(), 0)
	}
	m.scrollbackCopy, m.scrollbackMouse = nil, CopyMouseGesture{}
	if b != nil {
		b.OutputMode = false
	}
}

// ScrollbackCopyLine is the whole line of the output under the cursor, with
// the rows it wraps to joined.
func (m *OS) ScrollbackCopyLine() string {
	q := m.scrollbackCopyOn()
	if q == nil {
		return ""
	}
	at := q.top() + q.cm.CursorY
	if at < 0 || at >= len(q.rows) {
		return ""
	}
	return q.lines[q.rows[at].line]
}

// ScrollbackMouse is the press on the output of the scrollback browser.
func (m *OS) ScrollbackMouse() *CopyMouseGesture { return &m.scrollbackMouse }

// ScrollbackCopyCell is screen cell x, y as a cell of the output, and the
// rows the view shows. ok is false outside the output view. The cell may lie
// above or below the view.
func (m *OS) ScrollbackCopyCell(x, y int) (cx, cy, rows int, ok bool) {
	q := m.scrollbackCopyOn()
	if q == nil {
		return 0, 0, 0, false
	}
	return x - q.x0, y - q.y0, q.h, true
}

// ScrollbackCopyOnText reports whether screen cell x, y is on the output the
// scrollback browser shows.
func (m *OS) ScrollbackCopyOnText(x, y int) bool {
	q := m.scrollbackCopyOn()
	cx, cy, rows, ok := m.ScrollbackCopyCell(x, y)
	return ok && cx >= 0 && cx < q.w && cy >= 0 && cy < rows
}

// ScrollbackCopyFinish copies text, a mouse selection's, when
// appearance.copy_on_select is on. The copy of a double click waits for the
// double click time, so a third click copies the line and not the word.
func (m *OS) ScrollbackCopyFinish(text string, clicks int) tea.Cmd {
	if text == "" || !m.Settings.CopyOnSelect {
		return nil
	}
	if clicks == 2 {
		return m.DeferCopyToClipboard(text, m.DoubleClickWindow()-time.Since(m.scrollbackMouse.count.At))
	}
	return batchCmds(m.CopyToClipboard(text), m.SaveToPasteBuffers(text))
}

// ScrollbackCopyWheel scrolls the output delta rows down, or up when delta is
// negative. The selection stays on its text.
func (m *OS) ScrollbackCopyWheel(delta int) {
	q := m.scrollbackCopyOn()
	if q == nil {
		return
	}
	q.SetScrollOffset(q.offset - delta)
	q.cm.ScrollOffset = q.offset
	if q.cm.State.InVisual() {
		q.cm.VisualEnd.Y = q.top() + q.cm.CursorY
	}
}

func (m *OS) scrollbackAutoScroll() bool {
	g := &m.scrollbackMouse
	q := m.scrollbackCopyOn()
	if !g.Armed || g.Dir == 0 || q == nil {
		return false
	}
	q.SetScrollOffset(q.offset - g.Dir)
	cm := &q.cm
	cm.ScrollOffset = q.offset
	if g.Dir < 0 {
		cm.CursorY = 0
	} else {
		cm.CursorY = max(q.h-1, 0)
	}
	if cm.State.InVisual() {
		cm.VisualEnd.Y = q.top() + cm.CursorY
		if cm.State == terminal.CopyModeVisualChar {
			cm.VisualEnd.X = cm.CursorX
		}
	}
	return true
}

func (m *OS) scrollbackCopySync() *scrollbackCopy {
	q := m.scrollbackCopyOn()
	if q == nil {
		return nil
	}
	g, ok := m.browserGeometry(q.of)
	if ok && g.rightW == q.w && g.paneH-1 == q.avail {
		q.x0 = g.leftW + browserTextLeft
		return q
	}
	line, at := 0, 0
	if i := q.top() + q.cm.CursorY; i >= 0 && i < len(q.rows) {
		line, at = q.rows[i].line, q.rows[i].at
	}
	next := m.scrollbackCopyBuild()
	if next == nil {
		m.ScrollbackCopyEnd()
		return nil
	}
	next.place(next.rowAt(line, at))
	m.scrollbackCopy = next
	return next
}

func (q *scrollbackCopy) rowText(i int, fg color.Color) string {
	r := q.rows[i]
	line := q.lines[r.line]
	if q.styled != nil {
		return ansi.Cut(q.styled[r.line], quickLookColOf(line, r.at), quickLookColOf(line, r.end))
	}
	return coloredText(fg, line[r.at:r.end])
}

func (m *OS) drawScrollbackCopy(q *scrollbackCopy, fg color.Color, top int, marks bool) []string {
	q.canvas = q.canvas.reset(q.w, q.h, nil)
	for y := 0; y < q.h && top+y < len(q.rows); y++ {
		q.canvas.draw(0, y, q.w, q.rowText(top+y, fg))
	}
	if marks {
		drawCopyMarks(q.canvas, m.marks(), &q.cm, 0, 0, q.w, q.h, top)
	}
	return strings.Split(q.canvas.render(), "\n")
}

func (q *scrollbackCopy) lineOf(row int) (line, total int) {
	if row >= 0 && row < len(q.rows) {
		line = q.rows[row].line + 1
	}
	return line, len(q.lines)
}
