// Package behavior holds the headless parts of the kit: state and input
// handling with no drawing. Components embed them and draw their own way.
package behavior

import (
	"time"
	"unicode"
	"unicode/utf8"

	"tuios.dev/cell"
	"tuios.dev/ui"
)

const typeaheadReset = 800 * time.Millisecond

// List is the state of a vertical list: the cursor, the scroll offset and
// typeahead. It knows the number of rows only when told, so the rows can be
// virtual.
type List struct {
	// Cursor is the row with the cursor.
	Cursor int
	// Offset is the first visible row.
	Offset int
	// Rect is where the rows drew last. Draw sets it; Update maps the
	// pointer through it.
	Rect cell.Rect
	// Skip reports rows the cursor cannot land on, such as section headers
	// and disabled rows. Nil skips none.
	Skip func(i int) bool
	// Label is the text typeahead matches. Nil turns typeahead off, and j
	// and k move the cursor.
	Label func(i int) string
	// Wrap moves the cursor from the last row to the first and back.
	Wrap bool
	// Scrolloff keeps this many rows visible above and below the cursor.
	Scrolloff int

	typed   []byte
	typedAt time.Time
}

// Height is the number of visible rows.
func (l *List) Height() int { return max(l.Rect.H, 1) }

func (l *List) skip(i int) bool { return l.Skip != nil && l.Skip(i) }

// Move moves the cursor by d rows, past rows Skip names, and keeps it in
// view. It reports whether the cursor moved.
func (l *List) Move(d, n int) bool {
	if n <= 0 {
		return false
	}
	old := l.Cursor
	i := l.Cursor
	step := 1
	if d < 0 {
		step, d = -1, -d
	}
	for d > 0 {
		j := i + step
		for j >= 0 && j < n && l.skip(j) {
			j += step
		}
		if j < 0 || j >= n {
			if !l.Wrap {
				break
			}
			if j < 0 {
				j = n - 1
			} else {
				j = 0
			}
			for j >= 0 && j < n && l.skip(j) {
				j += step
			}
			if j < 0 || j >= n {
				break
			}
		}
		i = j
		d--
	}
	l.Cursor = i
	l.Clamp(n)
	return l.Cursor != old
}

// Jump puts the cursor on row i, or the nearest row after it that Skip does
// not name, and keeps it in view.
func (l *List) Jump(i, n int) {
	if n <= 0 {
		l.Cursor, l.Offset = 0, 0
		return
	}
	i = max(0, min(i, n-1))
	for j := i; j < n; j++ {
		if !l.skip(j) {
			l.Cursor = j
			l.Clamp(n)
			return
		}
	}
	for j := i - 1; j >= 0; j-- {
		if !l.skip(j) {
			l.Cursor = j
			break
		}
	}
	l.Clamp(n)
}

// Clamp keeps the cursor and the offset inside n rows, with the cursor in
// view.
func (l *List) Clamp(n int) {
	h := l.Height()
	if n <= 0 {
		l.Cursor, l.Offset = 0, 0
		return
	}
	l.Cursor = max(0, min(l.Cursor, n-1))
	off := min(l.Scrolloff, (h-1)/2)
	if l.Cursor-off < l.Offset {
		l.Offset = l.Cursor - off
	}
	if l.Cursor+off >= l.Offset+h {
		l.Offset = l.Cursor + off - h + 1
	}
	l.Offset = max(0, min(l.Offset, n-h))
	for l.Offset > 0 && l.skip(l.Offset-1) && l.Cursor < l.Offset-1+h {
		l.Offset--
	}
}

// Scroll moves the view by d rows without moving the cursor.
func (l *List) Scroll(d, n int) {
	l.Offset = max(0, min(l.Offset+d, n-l.Height()))
}

// Visible reports the rows in view: from first, count rows.
func (l *List) Visible(n int) (first, count int) {
	first = max(0, min(l.Offset, n))
	return first, max(0, min(l.Height(), n-first))
}

// Update handles keys and the pointer for a list of n rows. It returns
// Select when the cursor moves, Activate on enter or a double click, and
// Handled for a scroll.
func (l *List) Update(ev ui.Event, n int) ui.Action {
	switch ev.Kind {
	case ui.KeyEvent:
		return l.key(ev, n)
	case ui.MouseEvent:
		return l.mouse(ev.Mouse, n)
	}
	return ui.Action{}
}

func (l *List) moved(ok bool) ui.Action {
	if ok {
		return ui.Action{Kind: ui.Select, Index: l.Cursor}
	}
	return ui.Action{Kind: ui.Handled, Index: l.Cursor}
}

func (l *List) key(ev ui.Event, n int) ui.Action {
	switch ev.Key {
	case "up", "ctrl+p":
		return l.moved(l.Move(-1, n))
	case "down", "ctrl+n":
		return l.moved(l.Move(1, n))
	case "pgup", "ctrl+b":
		return l.moved(l.Move(-l.Height(), n))
	case "pgdown", "ctrl+f":
		return l.moved(l.Move(l.Height(), n))
	case "home":
		old := l.Cursor
		l.Jump(0, n)
		return l.moved(l.Cursor != old)
	case "end":
		old := l.Cursor
		l.Cursor = n - 1
		for l.Cursor > 0 && l.skip(l.Cursor) {
			l.Cursor--
		}
		l.Clamp(n)
		return l.moved(l.Cursor != old)
	case "enter":
		if n == 0 {
			return ui.Action{}
		}
		return ui.Action{Kind: ui.Activate, Index: l.Cursor}
	}
	if l.Label == nil {
		switch ev.Key {
		case "k":
			return l.moved(l.Move(-1, n))
		case "j":
			return l.moved(l.Move(1, n))
		case "g":
			old := l.Cursor
			l.Jump(0, n)
			return l.moved(l.Cursor != old)
		case "G", "shift+g":
			return l.key(ui.Event{Kind: ui.KeyEvent, Key: "end"}, n)
		}
		return ui.Action{}
	}
	if ev.Printable() && ev.Text != " " {
		return l.typeahead(ev.Text, n)
	}
	return ui.Action{}
}

// Typeahead is what typeahead has collected so far.
func (l *List) Typeahead() string { return string(l.typed) }

func (l *List) typeahead(s string, n int) ui.Action {
	now := time.Now()
	if now.Sub(l.typedAt) > typeaheadReset {
		l.typed = l.typed[:0]
	}
	l.typedAt = now
	l.typed = append(l.typed, s...)
	q := string(l.typed)
	start := l.Cursor
	if len(l.typed) == len(s) {
		start++
	}
	for k := range n {
		i := (start + k) % n
		if !l.skip(i) && hasFoldPrefix(l.Label(i), q) {
			old := l.Cursor
			l.Cursor = i
			l.Clamp(n)
			return l.moved(old != i)
		}
	}
	return ui.Action{Kind: ui.Handled, Index: l.Cursor}
}

func hasFoldPrefix(s, prefix string) bool {
	for prefix != "" {
		if s == "" {
			return false
		}
		a, na := utf8.DecodeRuneInString(s)
		b, nb := utf8.DecodeRuneInString(prefix)
		if unicode.ToLower(a) != unicode.ToLower(b) {
			return false
		}
		s, prefix = s[na:], prefix[nb:]
	}
	return true
}

// RowAt is the row under x, y, or ok false.
func (l *List) RowAt(x, y, n int) (int, bool) {
	r := l.Rect
	if x < r.X || x >= r.X+r.W || y < r.Y || y >= r.Y+r.H {
		return 0, false
	}
	i := l.Offset + y - r.Y
	if i < 0 || i >= n {
		return 0, false
	}
	return i, true
}

func (l *List) mouse(m ui.Mouse, n int) ui.Action {
	switch m.Action {
	case ui.Wheel:
		if _, ok := l.RowAt(m.X, m.Y, max(n, l.Offset+l.Height())); !ok && !inside(l.Rect, m.X, m.Y) {
			return ui.Action{}
		}
		switch m.Button {
		case ui.WheelUp:
			l.Scroll(-3, n)
		case ui.WheelDown:
			l.Scroll(3, n)
		default:
			return ui.Action{}
		}
		return ui.Action{Kind: ui.Handled, Index: l.Cursor}
	case ui.Press:
		if m.Button != ui.Left {
			return ui.Action{}
		}
		i, ok := l.RowAt(m.X, m.Y, n)
		if !ok {
			return ui.Action{}
		}
		if l.skip(i) {
			return ui.Action{Kind: ui.Handled, Index: l.Cursor}
		}
		l.Cursor = i
		l.Clamp(n)
		if m.Count >= 2 {
			return ui.Action{Kind: ui.Activate, Index: i}
		}
		return ui.Action{Kind: ui.Select, Index: i}
	}
	return ui.Action{}
}

func inside(r cell.Rect, x, y int) bool {
	return x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H
}
