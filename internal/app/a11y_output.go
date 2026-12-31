package app

import (
	"strings"
	"unicode/utf8"

	uv "github.com/charmbracelet/ultraviolet"
	"tuios.dev/vt"

	"github.com/Gaurav-Gosain/tuios/internal/a11y"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

type a11yOutput struct {
	pane  string
	epoch uint64
	row   int64
	ok    bool
}

const a11yOutputRead = 64

func (m *OS) a11yPaneText(t *a11y.Tree) {
	w := m.GetFocusedWindow()
	n, _, ok := t.Find(t.Focus)
	if !ok || n.Role != a11y.RoleTerminal || w == nil || n.ID != "pane:"+w.ID {
		m.a11yOut.ok = false
		return
	}
	if w.Terminal == nil || m.DrawsTML(w) {
		m.a11yOut.ok = false
		return
	}
	if !w.TryRLockIO() {
		return
	}
	defer w.RUnlockIO()
	n.Text, n.Caret, n.Top = a11yScreenText(w)
	n.TextReady = true
	if w.IsAltScreen() || w.ScrollbackOffset > 0 || w.InCopyMode() {
		m.a11yOut.ok = false
		return
	}
	t.Output, t.More = m.a11yOut.next(w)
}

func (o *a11yOutput) next(w *terminal.Window) (lines []string, more int) {
	term := w.Terminal
	base, _ := term.ScrollbackBase()
	held := term.ScrollbackLen() //tuios:allow-history new output lands in the client emulator, never in the daemon pages
	row := base + int64(held) + int64(term.CursorPosition().Y)
	prev := *o
	*o = a11yOutput{pane: w.ID, epoch: term.ScrollbackEpoch(), row: row, ok: true}
	if !prev.ok || prev.pane != o.pane || prev.epoch != o.epoch {
		return nil, 0
	}
	for n := prev.row + 1; n < row; n++ {
		if len(lines) == a11yOutputRead {
			more += int(row - n)
			break
		}
		text, _ := a11yRowText(term, n-base, held, 0, false)
		if s := a11yWords(text); s != "" {
			lines = append(lines, s)
		}
	}
	return lines, more
}

func a11yRowText(term vt.Terminal, idx int64, held, cursor int, visible bool) (string, int) {
	y := int(idx) - held
	var line uv.Line
	cols := term.Width()
	if idx < 0 || y >= term.Height() {
		n := min(max(cursor, 0), cols)
		return strings.Repeat(" ", n), n
	}
	if y < 0 {
		line = term.ScrollbackLine(int(idx)) //tuios:allow-history new output lands in the client emulator, never in the daemon pages
		if visible {
			line = vt.ClipHistoryRow(line, cols)
		} else {
			cols = len(line)
		}
	}
	var b strings.Builder
	ci, _ := term.(cellIntoGrid)
	var scratch uv.Cell
	prefixBytes := 0
	for x := range cols {
		var c *uv.Cell
		if y >= 0 {
			c = readGridCell(term, ci, x, y, &scratch)
		} else if x < len(line) {
			c = &line[x]
		}
		if c != nil && x < cursor && x+c.Width > cursor {
			cursor = x
		}
		writeCell(&b, c)
		if x < cursor {
			prefixBytes = b.Len()
		}
	}
	s := b.String()
	keep := max(prefixBytes, len(strings.TrimRight(s, " ")))
	return s[:keep], utf8.RuneCountInString(s[:prefixBytes])
}

func writeCell(b *strings.Builder, c *uv.Cell) {
	switch {
	case c == nil:
		b.WriteByte(' ')
	case c.Content == "" && c.Width == 0:
	case c.Content == "":
		b.WriteByte(' ')
	default:
		b.WriteString(c.Content)
	}
}

func a11yScreenText(w *terminal.Window) (text string, caret int, top int64) {
	term := w.Terminal
	pos := term.CursorPosition()
	curX, curY := pos.X, pos.Y
	if w.InCopyMode() {
		curX, curY = w.CopyMode.CursorX, w.CopyMode.CursorY
	}
	held, top := 0, int64(-1)
	if !w.IsAltScreen() {
		held = term.ScrollbackLen() //tuios:allow-history copy mode shows these rows, and the reader reads what the screen shows
		base, _ := term.ScrollbackBase()
		top = base + int64(held-w.ScrollbackOffset)
	}
	rows := make([]string, term.Height())
	for y := range rows {
		x := 0
		if y == curY {
			x = curX
		}
		row, offset := a11yRowText(term, int64(held-w.ScrollbackOffset+y), held, x, true)
		rows[y] = row
		if y < curY {
			caret += utf8.RuneCountInString(row) + 1
		} else if y == curY {
			caret += offset
		}
	}
	return strings.Join(rows, "\n"), caret, top
}
