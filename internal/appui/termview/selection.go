package termview

import (
	"strings"
	"unicode"
)

// Point is a cell of the pane's whole text: Row counts from the oldest row
// the pane ever had, so a point keeps its place as output scrolls it into
// the scrollback.
type Point struct {
	Row int64
	Col int
}

// Selection is the cells from Anchor to Head, both included.
type Selection struct {
	Anchor, Head Point
}

func (s Selection) ordered() (Point, Point) {
	a, b := s.Anchor, s.Head
	if b.Row < a.Row || (b.Row == a.Row && b.Col < a.Col) {
		a, b = b, a
	}
	return a, b
}

// PointAt is the cell under column x and row y of the view.
func (t *Term) PointAt(x, y int) Point {
	t.mu.Lock()
	defer t.mu.Unlock()
	y = max(0, min(y, t.emu.Height()-1))
	x = max(0, min(x, t.emu.Width()-1))
	return Point{Row: t.topLocked() + int64(y), Col: x}
}

// Select starts a selection at p, as a press starts a drag.
func (t *Term) Select(p Point) {
	t.mu.Lock()
	t.sel, t.selOn = Selection{Anchor: p, Head: p}, true
	t.mu.Unlock()
	t.notify()
}

// Extend moves the selection's head to p, as a drag does.
func (t *Term) Extend(p Point) {
	t.mu.Lock()
	if t.selOn {
		t.sel.Head = p
	}
	t.mu.Unlock()
	t.notify()
}

// SelectWord selects the word under p, as a double tap or click does.
func (t *Term) SelectWord(p Point) {
	t.mu.Lock()
	line := lineCells(t.lineLocked(p.Row))
	a, b := p.Col, p.Col
	isWord := func(i int) bool {
		if i < 0 || i >= len(line) {
			return false
		}
		if line[i] == "" {
			return i > 0 && line[i-1] != " "
		}
		r := []rune(line[i])[0]
		return unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("_-./~:@", r)
	}
	if isWord(p.Col) {
		for isWord(a - 1) {
			a--
		}
		for isWord(b + 1) {
			b++
		}
	}
	t.sel, t.selOn = Selection{Anchor: Point{p.Row, a}, Head: Point{p.Row, b}}, true
	t.mu.Unlock()
	t.notify()
}

// ClearSelection drops the selection.
func (t *Term) ClearSelection() {
	t.mu.Lock()
	t.selOn = false
	t.mu.Unlock()
	t.notify()
}

// HasSelection reports whether a selection is set.
func (t *Term) HasSelection() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.selOn
}

// SelectedText is the selection's text, logical lines joined by newlines with their
// trailing blanks cut. A row that went out of the scrollback reads empty.
func (t *Term) SelectedText() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.selOn {
		return ""
	}
	from, to := t.sel.ordered()
	var b strings.Builder
	for row := from.Row; row <= to.Row; row++ {
		cells := lineCells(t.lineLocked(row))
		a, z := 0, len(cells)
		if row == from.Row {
			a = min(from.Col, len(cells))
		}
		if row == to.Row {
			z = min(to.Col+1, len(cells))
		}
		wrap := row < to.Row && t.wrappedLocked(row)
		if a < z {
			text := strings.Join(cells[a:z], "")
			if !wrap {
				text = strings.TrimRight(text, " ")
			}
			b.WriteString(text)
		}
		if row < to.Row && !wrap {
			b.WriteByte('\n')
		}
	}
	return b.String()
}
