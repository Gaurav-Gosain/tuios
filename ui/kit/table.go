package kit

import (
	"slices"
	"sort"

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

type tableColSpec struct {
	title    string
	width    int
	min      int
	grow     int
	align    Align
	priority int
	canSort  bool
}

type tableCore struct {
	order           []int
	sortedLen       int
	sortedKey       int
	widths, xs      []int
	cols            []tableColSpec
	head, body      cell.Rect
	track           cell.Rect
	drag            bool
	grab            int
	resize, resize0 int
}

func (c *tableCore) Index(i int) int {
	if c.order != nil && i >= 0 && i < len(c.order) {
		return c.order[i]
	}
	return i
}

func (c *tableCore) Resort() { c.sortedLen = -1 }

func (c *tableCore) sorted(n, ncols int, cursor *int, sortCol int, desc bool, less func(i, j int) bool) bool {
	key := sortCol
	if desc {
		key = -key
	}
	if n == c.sortedLen && key == c.sortedKey {
		return false
	}
	cur, none := c.Index(*cursor), *cursor < 0
	c.sortedLen, c.sortedKey = n, key
	if sortCol <= 0 || sortCol > ncols || less == nil {
		c.order = nil
		if !none {
			*cursor = min(max(cur, 0), max(n-1, 0))
		}
		return true
	}
	c.order = slices.Grow(c.order[:0], n)[:n]
	for i := range c.order {
		c.order[i] = i
	}
	sort.SliceStable(c.order, less)
	if !none {
		*cursor = max(slices.Index(c.order, cur), 0)
	}
	return true
}

func (c *tableCore) solve(w, gap int) {
	cols := c.cols
	n := len(cols)
	c.widths = slices.Grow(c.widths[:0], n)[:n]
	c.xs = slices.Grow(c.xs[:0], n)[:n]
	for i := range cols {
		col := &cols[i]
		mw := col.min
		if mw <= 0 {
			mw = max(cellstr.Width(col.title), 3)
		}
		if col.width > 0 {
			mw = max(col.width, mw)
		}
		c.widths[i] = mw
	}
	for {
		need, shown := 0, 0
		for i := range c.widths {
			if c.widths[i] > 0 {
				need += c.widths[i]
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
			if c.widths[i] > 0 && (low < 0 || cols[i].priority < cols[low].priority) {
				low = i
			}
		}
		c.widths[low] = 0
	}
	grow := 0
	for i := range cols {
		if c.widths[i] > 0 && cols[i].width == 0 {
			grow += max(cols[i].grow, 1)
		}
	}
	for i := 0; i < n && w > 0 && grow > 0; i++ {
		col := &cols[i]
		if c.widths[i] == 0 || col.width > 0 {
			continue
		}
		share := w * max(col.grow, 1) / grow
		grow -= max(col.grow, 1)
		w -= share
		c.widths[i] += share
	}
	x := 0
	for i := range cols {
		c.xs[i] = x
		if c.widths[i] > 0 {
			x += c.widths[i] + gap
		}
	}
}

func (c *tableCore) drawHead(f *ui.Frame, r cell.Rect, id hit.ID, rule bool, n, cursor, sortCol int, desc bool, resorted bool, scroll *behavior.Scroll) (float64, int, dataGlyphs) {
	pad, gap := 2, 2
	c.head = cell.Rect{X: r.X, Y: r.Y, W: r.W, H: 1}
	c.body = cell.Rect{X: r.X, Y: r.Y + 1, W: r.W, H: r.H - 1}
	if rule && r.H > 2 {
		c.body.Y, c.body.H = r.Y+2, r.H-2
		fillRuneRow(f, r.X+pad, r.X+r.W-pad, r.Y+1, glyph(f).rule, f.Style(tableRule, 0))
	}
	scroll.SetSize(n, c.body.H)
	if resorted {
		scroll.Reveal(cursor, 1)
	}
	at := scroll.Shown(f.Now, f.Motion)
	if wt, ok := scroll.Next(f.Now); ok {
		f.Wake(wt)
	}
	inner := r.W - 2*pad
	if scroll.Overflows() {
		inner--
	}
	c.solve(inner, gap)
	x0 := r.X + pad
	g := glyph(f)

	f.Region(hit.Region{Rect: r, ID: id, Kind: hit.Area, Focusable: true})
	f.Fill(c.head, f.Style(tableHead, 0))
	for i := range c.cols {
		col := &c.cols[i]
		w := c.widths[i]
		if w == 0 {
			continue
		}
		x := x0 + c.xs[i]
		st := f.Style(tableHead, 0)
		sorted := sortCol == i+1 && col.canSort
		if sorted {
			st = f.Style(tableSort, 0)
		}
		a := col.align
		tw := w
		if sorted {
			tw -= 2
		}
		if a == AlignEnd && sorted {
			arrow := g.sortUp
			if desc {
				arrow = g.sortDown
			}
			k := min(cellstr.Width(col.title), tw)
			f.Set(x+w-k-2, c.head.Y, arrow, f.Style(tableArrow, 0))
			textIn(f, x+2, c.head.Y, tw, col.title, st, AlignEnd)
		} else {
			k := textIn(f, x, c.head.Y, tw, col.title, st, a)
			if sorted {
				arrow := g.sortUp
				if desc {
					arrow = g.sortDown
				}
				f.Set(x+min(k+1, tw), c.head.Y, arrow, f.Style(tableArrow, 0))
			}
		}
		f.Region(hit.Region{Rect: cell.Rect{X: x, Y: c.head.Y, W: w, H: 1}, ID: id.Sub(1000 + i), Kind: hit.Button, Cursor: hit.CursorPointer, Index: i})
		if col.width > 0 || i+1 < len(c.cols) && c.widths[i+1] > 0 {
			ex := x + w
			eid := id.Sub(2000 + i)
			f.Region(hit.Region{Rect: cell.Rect{X: ex, Y: c.head.Y, W: 1, H: 1}, ID: eid, Kind: hit.Handle, Cursor: hit.CursorResizeH, Index: i})
			if f.Hovered(eid) || c.resize == i+1 {
				f.Set(ex, c.head.Y, g.guide, f.Style(tableEdge, 0))
			}
		}
	}
	return at, x0, g
}

func (c *tableCore) drawBar(f *ui.Frame, r cell.Rect, id hit.ID, scroll *behavior.Scroll, at float64) {
	c.track = cell.Rect{}
	if scroll.Overflows() {
		c.track = cell.Rect{X: r.X + r.W - 1, Y: c.body.Y, W: 1, H: c.body.H}
		drawBar(f, c.track, scroll, at, c.drag, id.Sub(3000))
	}
}

func (c *tableCore) sortBy(colIdx, ncols int, canSort bool, col, sortCol *int, desc *bool) {
	if colIdx < 0 || colIdx >= ncols || !canSort {
		return
	}
	*col = colIdx
	switch {
	case *sortCol != colIdx+1:
		*sortCol, *desc = colIdx+1, false
	case !*desc:
		*desc = true
	default:
		*sortCol, *desc = 0, false
	}
}

func (c *tableCore) move(i, n int, cursor *int, scroll *behavior.Scroll) ui.Action {
	if n == 0 {
		return ui.Action{Kind: ui.Handled}
	}
	*cursor = min(max(i, 0), n-1)
	scroll.Reveal(*cursor, 1)
	return ui.Action{Kind: ui.Select, Index: c.Index(*cursor)}
}

func (c *tableCore) update(ev ui.Event, n, ncols int, cursor, col, sortCol *int, desc *bool, scroll *behavior.Scroll, canSort func(int) bool, colWidth func(int) *int, colMin func(int) int) ui.Action {
	switch ev.Kind {
	case ui.KeyEvent:
		switch ev.Key {
		case "up", "k":
			return c.move(*cursor-1, n, cursor, scroll)
		case "down", "j":
			return c.move(*cursor+1, n, cursor, scroll)
		case "pgup", "ctrl+b":
			return c.move(*cursor-max(c.body.H-1, 1), n, cursor, scroll)
		case "pgdown", "ctrl+f":
			return c.move(*cursor+max(c.body.H-1, 1), n, cursor, scroll)
		case "home", "g":
			return c.move(0, n, cursor, scroll)
		case "end", "G":
			return c.move(n-1, n, cursor, scroll)
		case "left", "h":
			*col = max(*col-1, 0)
			return ui.Action{Kind: ui.Handled}
		case "right", "l":
			*col = min(*col+1, max(ncols-1, 0))
			return ui.Action{Kind: ui.Handled}
		case "s":
			c.sortBy(*col, ncols, *col >= 0 && *col < ncols && canSort(*col), col, sortCol, desc)
			return ui.Action{Kind: ui.Handled}
		case "enter":
			if n > 0 {
				return ui.Action{Kind: ui.Activate, Index: c.Index(*cursor)}
			}
		}
	case ui.MouseEvent:
		m := ev.Mouse
		if c.resize > 0 {
			idx := c.resize - 1
			switch m.Action {
			case ui.Motion:
				*colWidth(idx) = max(m.X-c.resize0, colMin(idx))
			case ui.Release:
				c.resize = 0
			}
			return ui.Action{Kind: ui.Handled}
		}
		if barMouse(scroll, m, c.track, &c.drag, &c.grab) {
			return ui.Action{Kind: ui.Handled}
		}
		if m.Action == ui.Wheel && inside(c.body, m.X, m.Y) {
			return wheel(scroll, m)
		}
		if m.Action != ui.Press || m.Button != ui.Left {
			return ui.Action{}
		}
		if inside(c.head, m.X, m.Y) {
			x := m.X - c.head.X - 2
			for i := range ncols {
				w := c.widths[i]
				if w == 0 {
					continue
				}
				if x == c.xs[i]+w {
					c.resize, c.resize0 = i+1, c.head.X+2+c.xs[i]
					wp := colWidth(i)
					if *wp == 0 {
						*wp = w
					}
					return ui.Action{Kind: ui.Handled}
				}
				if x >= c.xs[i] && x < c.xs[i]+w {
					c.sortBy(i, ncols, canSort(i), col, sortCol, desc)
					return ui.Action{Kind: ui.Handled}
				}
			}
			return ui.Action{Kind: ui.Handled}
		}
		if !inside(c.body, m.X, m.Y) {
			return ui.Action{}
		}
		i := scroll.Offset + m.Y - c.body.Y
		if i >= n {
			return ui.Action{Kind: ui.Handled}
		}
		*cursor = i
		if m.Count >= 2 {
			return ui.Action{Kind: ui.Activate, Index: c.Index(*cursor)}
		}
		return ui.Action{Kind: ui.Select, Index: c.Index(*cursor)}
	}
	return ui.Action{}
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

	tableCore
}

// Current is the model index of the cursor row, or -1 when the table is
// empty.
func (t *Table[T]) Current() int {
	if t.Len() == 0 {
		return -1
	}
	return t.Index(t.Cursor)
}

// Draw draws the head on the first row of r and the rows under it.
func (t *Table[T]) Draw(f *ui.Frame, r cell.Rect) {
	if r.Empty() {
		return
	}
	n := t.Len()
	var less func(i, j int) bool
	if t.Sort > 0 && t.Sort <= len(t.Columns) && t.Columns[t.Sort-1].Compare != nil {
		cmp, desc := t.Columns[t.Sort-1].Compare, t.Desc
		less = func(i, j int) bool {
			c := cmp(t.Row(t.order[i]), t.Row(t.order[j]))
			if desc {
				return c > 0
			}
			return c < 0
		}
	}
	resorted := t.sorted(n, len(t.Columns), &t.Cursor, t.Sort, t.Desc, less)
	if cap(t.cols) < len(t.Columns) {
		t.cols = make([]tableColSpec, len(t.Columns))
	} else {
		t.cols = t.cols[:len(t.Columns)]
	}
	atPreview := t.Scroll.Shown(f.Now, f.Motion)
	for i := range t.Columns {
		c := &t.Columns[i]
		a := c.Align
		if a == AlignAuto && n > 0 && c.Text != nil && numeric(c.Text(t.Row(t.Index(int(atPreview))))) {
			a = AlignEnd
		}
		t.cols[i] = tableColSpec{c.Title, c.Width, c.Min, c.Grow, a, c.Priority, c.Compare != nil}
	}
	at, x0, g := t.drawHead(f, r, t.ID, t.Rule, n, t.Cursor, t.Sort, t.Desc, resorted, &t.Scroll)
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
	t.drawBar(f, r, t.ID, &t.Scroll, at)
}

// Update handles keys and the pointer. Moving the cursor returns Select,
// enter and a double click return Activate, both with the model index.
func (t *Table[T]) Update(ev ui.Event) ui.Action {
	return t.update(ev, t.Len(), len(t.Columns), &t.Cursor, &t.Col, &t.Sort, &t.Desc, &t.Scroll,
		func(i int) bool { return t.Columns[i].Compare != nil },
		func(i int) *int { return &t.Columns[i].Width },
		func(i int) int {
			c := &t.Columns[i]
			if c.Min > 0 {
				return c.Min
			}
			return max(cellstr.Width(c.Title), 3)
		},
	)
}

// SortBy sorts by column c: first from the smallest, then from the
// largest, then back to the model's order.
func (t *Table[T]) SortBy(c int) {
	t.sortBy(c, len(t.Columns), c >= 0 && c < len(t.Columns) && t.Columns[c].Compare != nil, &t.Col, &t.Sort, &t.Desc)
}
