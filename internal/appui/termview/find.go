package termview

import (
	"strings"
	"unicode/utf8"
)

// Match is a place a search found: a row of the pane's whole text, as
// Point counts rows, and the columns [Col, End) it covers.
type Match struct {
	Row      int64
	Col, End int
}

// Find lists every place q is in the pane's text, the scrollback and the
// screen, the oldest first, without regard to case. A match does not cross
// rows. An empty q finds nothing.
func (t *Term) Find(q string) []Match {
	q = strings.ToLower(q)
	if q == "" {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	first := t.emu.HistoryDropped()
	last := t.historyLocked() + int64(t.emu.Height())
	var out []Match
	for row := first; row < last; row++ {
		cells := lineCells(t.lineLocked(row))
		var b strings.Builder
		cols := make([]int, 0, len(cells))
		for i, c := range cells {
			if c == "" {
				continue
			}
			lc := strings.ToLower(c)
			for range len(lc) {
				cols = append(cols, i)
			}
			b.WriteString(lc)
		}
		text := b.String()
		for at := 0; at < len(text); {
			i := strings.Index(text[at:], q)
			if i < 0 {
				break
			}
			start := at + i
			end := start + len(q)
			col := cols[start]
			endCol := cols[end-1] + 1
			out = append(out, Match{Row: row, Col: col, End: endCol})
			_, size := utf8.DecodeRuneInString(text[start:])
			at = start + max(size, 1)
		}
	}
	return out
}

// Show selects m and scrolls the view so that its row is in the middle
// of the pane, or on the live screen when it is there.
func (t *Term) Show(m Match) {
	t.mu.Lock()
	h := t.historyLocked()
	if m.Row >= h || t.emu.IsAltScreen() {
		t.offset = 0
	} else {
		t.offset = max(0, min(int(h-m.Row)+t.emu.Height()/2, t.emu.ScrollbackLen()))
	}
	t.sel, t.selOn = Selection{Anchor: Point{m.Row, m.Col}, Head: Point{m.Row, max(m.Col, m.End-1)}}, true
	t.mu.Unlock()
	t.notify()
}
