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
		if s := a11yWords(a11yRowText(term, n-base, held)); s != "" {
			lines = append(lines, s)
		}
	}
	return lines, more
}

func a11yRowText(term vt.Terminal, idx int64, held int) string {
	if idx < 0 {
		return ""
	}
	if idx < int64(held) {
		return lineText(term.ScrollbackLine(int(idx))) //tuios:allow-history new output lands in the client emulator, never in the daemon pages
	}
	y := int(idx - int64(held))
	if y >= term.Height() {
		return ""
	}
	var b strings.Builder
	ci, _ := term.(cellIntoGrid)
	var scratch uv.Cell
	for x := range term.Width() {
		writeCell(&b, readGridCell(term, ci, x, y, &scratch))
	}
	return strings.TrimRight(b.String(), " ")
}

func lineText(line uv.Line) string {
	var b strings.Builder
	for i := range line {
		writeCell(&b, &line[i])
	}
	return strings.TrimRight(b.String(), " ")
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
		rows[y] = a11yRowText(term, int64(held-w.ScrollbackOffset+y), held)
		width := utf8.RuneCountInString(rows[y])
		if y < curY {
			caret += width + 1
		} else if y == curY {
			if width < curX {
				rows[y] += strings.Repeat(" ", curX-width)
			}
			caret += curX
		}
	}
	return strings.Join(rows, "\n"), caret, top
}
