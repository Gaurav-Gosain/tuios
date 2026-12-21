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
	if w.Terminal == nil || w.IsAltScreen() || w.ScrollbackOffset > 0 || m.DrawsTML(w) {
		m.a11yOut.ok = false
		return
	}
	if !w.TryRLockIO() {
		return
	}
	defer w.RUnlockIO()
	n.Text, n.Caret = a11yScreenText(w)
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
	for x := range term.Width() {
		writeCell(&b, term.CellAt(x, y))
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

func a11yScreenText(w *terminal.Window) (string, int) {
	term := w.Terminal
	cur := term.CursorPosition()
	rows := make([]string, term.Height())
	caret := 0
	var b strings.Builder
	for y := range rows {
		b.Reset()
		for x := range term.Width() {
			writeCell(&b, term.CellAt(x, y))
		}
		rows[y] = strings.TrimRight(b.String(), " ")
		if y < cur.Y {
			caret += utf8.RuneCountInString(rows[y]) + 1
		} else if y == cur.Y {
			caret += min(cur.X, utf8.RuneCountInString(rows[y]))
		}
	}
	return strings.Join(rows, "\n"), caret
}
