package kit

import (
	"slices"

	"tuios.dev/cell"
	"tuios.dev/cellstr"
	"tuios.dev/ui"
	"tuios.dev/ui/behavior"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/token"
)

var (
	tableHead  = ui.DefineSlot("table.head", ui.Spec{Bg: ui.Fill, Fg: ui.Muted})
	tableSort  = ui.DefineSlot("table.head.sorted", ui.Spec{Bg: ui.Fill, Fg: ui.Ink})
	tableArrow = ui.DefineSlot("table.head.arrow", ui.Spec{Bg: ui.Fill, Fg: ui.Text, Tone: ui.Accent})
	tableEdge  = ui.DefineSlot("table.head.edge", ui.Spec{Bg: ui.Fill, Fg: ui.Strong})
	tableRule  = ui.DefineSlot("table.head.rule", ui.Spec{Bg: ui.Fill, Fg: ui.Border})
	tableRow   = ui.DefineSlot("table.row", ui.Spec{Bg: ui.Fill, Fg: ui.Ink})
	tableMuted = ui.DefineSlot("table.row.muted", ui.Spec{Bg: ui.Fill, Fg: ui.Muted})
	tableFaint = ui.DefineSlot("table.row.faint", ui.Spec{Bg: ui.Fill, Fg: ui.Faint})
	tableBar   = ui.DefineSlot("table.row.bar", ui.Spec{Bg: ui.Fill, Fg: ui.Ring})
)

// Column is one column of a table.
type Column[T any] struct {
	// Title is the column head.
	Title string
	// Width is a fixed width in cells. Zero makes the column share the
	// space the fixed columns leave, by Grow.
	Width int
	// Min is the narrowest the column gets. Zero is the title's width.
	Min int
	// Grow is the column's share of the leftover space. Zero counts as one.
	Grow int
	// Align places the text. AlignAuto puts numbers, durations and sizes at
	// the end.
	Align Align
	// Ink is the text tier of the cells.
	Ink Ink
	// Text is the cell text.
	Text func(it T) string
	// Draw draws the cell itself, in place of Text, such as a status dot
	// and a word. The frame's ground and state are the row's.
	Draw func(f *ui.Frame, r cell.Rect, it T)
	// Compare orders two rows for a sort. A column without it does not sort.
	Compare func(a, b T) int
	// Priority decides which columns stay when the table is too narrow:
	// the lowest drops first, and of equals the one furthest right.
	Priority int
}

// Table is a virtual table: it asks only for the rows it shows. The cursor
// is a row in the shown order, which a sort changes. Selection is quiet
// while the table does not have focus.
type Table[T any] struct {
	Columns []Column[T]
	// Row returns row i in the model's order. Len is the row count.
	Row func(i int) T
	Len func() int
	// ID names the table in the hit map. Set it once.
	ID hit.ID
	// Focused draws the focus bar and the stronger selection.
	Focused bool
	// Cursor is the selected row, in the shown order. A Cursor of -1
	// selects no row until a key moves it. Col is the column that s sorts
	// and left and right move.
	Cursor, Col int
	// Sort is the sorted column plus one. Zero is the model's order.
	Sort int
	// Desc sorts from the largest.
	Desc bool
	// Scroll is the body's scroll state.
	Scroll behavior.Scroll
	// Rule draws a hairline under the column heads.
	Rule bool

	order           []int
	sortedLen       int
	sortedKey       int
	widths, xs      []int
	head, body      cell.Rect
	track           cell.Rect
	drag            bool
	grab            int
	resize, resize0 int
}

// Index is the model index of the row shown at position i.
func (t *Table[T]) Index(i int) int {
	if t.order != nil && i >= 0 && i < len(t.order) {
		return t.order[i]
	}
	return i
}

// Current is the model index of the cursor row, or -1 when the table is
// empty.
func (t *Table[T]) Current() int {
	if t.Len() == 0 {
		return -1
	}
	return t.Index(t.Cursor)
}

// Resort sorts again on the next draw. Call it when rows changed in place.
func (t *Table[T]) Resort() { t.sortedLen = -1 }

func (t *Table[T]) sorted() bool {
	n := t.Len()
	key := t.Sort
	if t.Desc {
		key = -key
	}
	if n == t.sortedLen && key == t.sortedKey {
		return false
	}
	cur, none := t.Index(t.Cursor), t.Cursor < 0
	t.sortedLen, t.sortedKey = n, key
	if t.Sort <= 0 || t.Sort > len(t.Columns) || t.Columns[t.Sort-1].Compare == nil {
		t.order = nil
		if !none {
			t.Cursor = min(max(cur, 0), max(n-1, 0))
		}
		return true
	}
	t.order = slices.Grow(t.order[:0], n)[:n]
	for i := range t.order {
		t.order[i] = i
	}
	cmp, desc := t.Columns[t.Sort-1].Compare, t.Desc
	slices.SortStableFunc(t.order, func(a, b int) int {
		c := cmp(t.Row(a), t.Row(b))
		if desc {
			return -c
		}
		return c
	})
	if !none {
		t.Cursor = max(slices.Index(t.order, cur), 0)
	}
	return true
}

func (t *Table[T]) solve(w, gap int) {
	n := len(t.Columns)
	t.widths = slices.Grow(t.widths[:0], n)[:n]
	t.xs = slices.Grow(t.xs[:0], n)[:n]
	for i := range t.Columns {
		c := &t.Columns[i]
		mw := c.Min
		if mw <= 0 {
			mw = max(cellstr.Width(c.Title), 3)
		}
		if c.Width > 0 {
			mw = max(c.Width, mw)
		}
		t.widths[i] = mw
	}
	for {
		need, shown := 0, 0
		for i := range t.widths {
			if t.widths[i] > 0 {
				need += t.widths[i]
				shown++
			}
		}
		need += gap * max(shown-1, 0)
		if need <= w || shown == 0 {
			w -= need
			break
		}
		low := -1
		for i := n - 1; i >= 0; i-- {
			if t.widths[i] > 0 && (low < 0 || t.Columns[i].Priority < t.Columns[low].Priority) {
				low = i
			}
		}
		t.widths[low] = 0
	}
	grow := 0
	for i := range t.Columns {
		if t.widths[i] > 0 && t.Columns[i].Width == 0 {
			grow += max(t.Columns[i].Grow, 1)
		}
	}
	for i := 0; i < n && w > 0 && grow > 0; i++ {
		c := &t.Columns[i]
		if t.widths[i] == 0 || c.Width > 0 {
			continue
		}
		share := w * max(c.Grow, 1) / grow
		grow -= max(c.Grow, 1)
		w -= share
		t.widths[i] += share
	}
	x := 0
	for i := range t.Columns {
		t.xs[i] = x
		if t.widths[i] > 0 {
			x += t.widths[i] + gap
		}
	}
}

// Draw draws the head on the first row of r and the rows under it.
func (t *Table[T]) Draw(f *ui.Frame, r cell.Rect) {
	if r.Empty() {
		return
	}
	resorted := t.sorted()
	n := t.Len()
	pad, gap := 2, 2
	t.head = cell.Rect{X: r.X, Y: r.Y, W: r.W, H: 1}
	t.body = cell.Rect{X: r.X, Y: r.Y + 1, W: r.W, H: r.H - 1}
	if t.Rule && r.H > 2 {
		t.body.Y, t.body.H = r.Y+2, r.H-2
		rs, rr := f.Style(tableRule, 0), glyph(f).rule
		for x := r.X + pad; x < r.X+r.W-pad; x++ {
			f.Set(x, r.Y+1, rr, rs)
		}
	}
	t.Scroll.SetSize(n, t.body.H)
	if resorted {
		t.Scroll.Reveal(t.Cursor, 1)
	}
	at := t.Scroll.Shown(f.Now, f.Motion)
	if wt, ok := t.Scroll.Next(f.Now); ok {
		f.Wake(wt)
	}
	inner := r.W - 2*pad
	if t.Scroll.Overflows() {
		inner--
	}
	t.solve(inner, gap)
	x0 := r.X + pad
	g := glyph(f)

	f.Region(hit.Region{Rect: r, ID: t.ID, Kind: hit.Area, Focusable: true})
	f.Fill(t.head, f.Style(tableHead, 0))
	for i := range t.Columns {
		c := &t.Columns[i]
		w := t.widths[i]
		if w == 0 {
			continue
		}
		x := x0 + t.xs[i]
		st := f.Style(tableHead, 0)
		sorted := t.Sort == i+1 && c.Compare != nil
		if sorted {
			st = f.Style(tableSort, 0)
		}
		a := c.Align
		if a == AlignAuto && n > 0 && c.Text != nil && numeric(c.Text(t.Row(t.Index(int(at))))) {
			a = AlignEnd
		}
		tw := w
		if sorted {
			tw -= 2
		}
		if a == AlignEnd && sorted {
			arrow := g.sortUp
			if t.Desc {
				arrow = g.sortDown
			}
			k := min(cellstr.Width(c.Title), tw)
			f.Set(x+w-k-2, t.head.Y, arrow, f.Style(tableArrow, 0))
			textIn(f, x+2, t.head.Y, tw, c.Title, st, AlignEnd)
		} else {
			k := textIn(f, x, t.head.Y, tw, c.Title, st, a)
			if sorted {
				arrow := g.sortUp
				if t.Desc {
					arrow = g.sortDown
				}
				f.Set(x+min(k+1, tw), t.head.Y, arrow, f.Style(tableArrow, 0))
			}
		}
		f.Region(hit.Region{Rect: cell.Rect{X: x, Y: t.head.Y, W: w, H: 1}, ID: t.ID.Sub(1000 + i), Kind: hit.Button, Cursor: hit.CursorPointer, Index: i})
		if c.Width > 0 || i+1 < len(t.Columns) && t.widths[i+1] > 0 {
			ex := x + w
			eid := t.ID.Sub(2000 + i)
			f.Region(hit.Region{Rect: cell.Rect{X: ex, Y: t.head.Y, W: 1, H: 1}, ID: eid, Kind: hit.Handle, Cursor: hit.CursorResizeH, Index: i})
			if f.Hovered(eid) || t.resize == i+1 {
				f.Set(ex, t.head.Y, g.guide, f.Style(tableEdge, 0))
			}
		}
	}

	first := int(at + 0.5)
	for y := range t.body.H {
		i := first + y
		ry := t.body.Y + y
		row := cell.Rect{X: r.X, Y: ry, W: r.W, H: 1}
		if t.Scroll.Overflows() {
			row.W--
		}
		if i >= n {
			f.Fill(row, f.Style(tableRow, 0))
			continue
		}
		id := t.ID.Sub(i)
		f.Region(hit.Region{Rect: row, ID: id, Kind: hit.Row, Index: i})
		var st token.State
		if f.Hovered(id) {
			st |= token.Hover
		}
		if i == t.Cursor {
			st |= token.Selected
			if t.Focused {
				st |= token.Focused
			}
		}
		fillRow(f, row, tableRow, st)
		prev := f.On(f.G, f.S|st)
		if st&(token.Selected|token.Focused) == token.Selected|token.Focused && !f.Flat() {
			f.Set(row.X, ry, g.bar, f.Style(tableBar, 0))
		}
		it := t.Row(t.Index(i))
		for c := range t.Columns {
			col := &t.Columns[c]
			w := t.widths[c]
			if w == 0 {
				continue
			}
			x := x0 + t.xs[c]
			if col.Draw != nil {
				col.Draw(f, cell.Rect{X: x, Y: ry, W: w, H: 1}, it)
				continue
			}
			if col.Text == nil {
				continue
			}
			slot := tableRow
			switch col.Ink {
			case InkMuted:
				slot = tableMuted
			case InkFaint:
				slot = tableFaint
			}
			textIn(f, x, ry, w, col.Text(it), f.Style(slot, 0), col.Align)
		}
		f.Restore(prev)
	}
	t.track = cell.Rect{}
	if t.Scroll.Overflows() {
		t.track = cell.Rect{X: r.X + r.W - 1, Y: t.body.Y, W: 1, H: t.body.H}
		drawBar(f, t.track, &t.Scroll, at, t.drag, t.ID.Sub(3000))
	}
}

// Update handles keys and the pointer. Moving the cursor returns Select,
// enter and a double click return Activate, both with the model index.
func (t *Table[T]) Update(ev ui.Event) ui.Action {
	n := t.Len()
	switch ev.Kind {
	case ui.KeyEvent:
		switch ev.Key {
		case "up", "k":
			return t.move(t.Cursor - 1)
		case "down", "j":
			return t.move(t.Cursor + 1)
		case "pgup", "ctrl+b":
			return t.move(t.Cursor - max(t.body.H-1, 1))
		case "pgdown", "ctrl+f":
			return t.move(t.Cursor + max(t.body.H-1, 1))
		case "home", "g":
			return t.move(0)
		case "end", "G":
			return t.move(n - 1)
		case "left", "h":
			t.Col = max(t.Col-1, 0)
			return ui.Action{Kind: ui.Handled}
		case "right", "l":
			t.Col = min(t.Col+1, max(len(t.Columns)-1, 0))
			return ui.Action{Kind: ui.Handled}
		case "s":
			t.SortBy(t.Col)
			return ui.Action{Kind: ui.Handled}
		case "enter":
			if n > 0 {
				return ui.Action{Kind: ui.Activate, Index: t.Current()}
			}
		}
	case ui.MouseEvent:
		return t.mouse(ev.Mouse)
	}
	return ui.Action{}
}

// SortBy sorts by column c: first from the smallest, then from the
// largest, then back to the model's order.
func (t *Table[T]) SortBy(c int) {
	if c < 0 || c >= len(t.Columns) || t.Columns[c].Compare == nil {
		return
	}
	t.Col = c
	switch {
	case t.Sort != c+1:
		t.Sort, t.Desc = c+1, false
	case !t.Desc:
		t.Desc = true
	default:
		t.Sort, t.Desc = 0, false
	}
}

func (t *Table[T]) move(i int) ui.Action {
	n := t.Len()
	if n == 0 {
		return ui.Action{Kind: ui.Handled}
	}
	t.Cursor = min(max(i, 0), n-1)
	t.Scroll.Reveal(t.Cursor, 1)
	return ui.Action{Kind: ui.Select, Index: t.Current()}
}

func (t *Table[T]) mouse(m ui.Mouse) ui.Action {
	if t.resize > 0 {
		c := &t.Columns[t.resize-1]
		switch m.Action {
		case ui.Motion:
			mw := c.Min
			if mw <= 0 {
				mw = max(cellstr.Width(c.Title), 3)
			}
			c.Width = max(m.X-t.resize0, mw)
		case ui.Release:
			t.resize = 0
		}
		return ui.Action{Kind: ui.Handled}
	}
	if barMouse(&t.Scroll, m, t.track, &t.drag, &t.grab) {
		return ui.Action{Kind: ui.Handled}
	}
	if m.Action == ui.Wheel && inside(t.body, m.X, m.Y) {
		return wheel(&t.Scroll, m)
	}
	if m.Action != ui.Press || m.Button != ui.Left {
		return ui.Action{}
	}
	if inside(t.head, m.X, m.Y) {
		x := m.X - t.head.X - 2
		for i := range t.Columns {
			w := t.widths[i]
			if w == 0 {
				continue
			}
			if x == t.xs[i]+w {
				t.resize, t.resize0 = i+1, t.head.X+2+t.xs[i]
				if t.Columns[i].Width == 0 {
					t.Columns[i].Width = w
				}
				return ui.Action{Kind: ui.Handled}
			}
			if x >= t.xs[i] && x < t.xs[i]+w {
				t.SortBy(i)
				return ui.Action{Kind: ui.Handled}
			}
		}
		return ui.Action{Kind: ui.Handled}
	}
	if !inside(t.body, m.X, m.Y) {
		return ui.Action{}
	}
	i := t.Scroll.Offset + m.Y - t.body.Y
	if i >= t.Len() {
		return ui.Action{Kind: ui.Handled}
	}
	t.Cursor = i
	if m.Count >= 2 {
		return ui.Action{Kind: ui.Activate, Index: t.Current()}
	}
	return ui.Action{Kind: ui.Select, Index: t.Current()}
}
