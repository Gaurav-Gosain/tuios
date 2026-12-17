package kit

import (
	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/behavior"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/motion"
	"tuios.dev/ui/token"
)

var (
	slotRow     = ui.DefineSlot("list.row", ui.Spec{Fg: ui.Ink, Bg: ui.Fill})
	slotRowBar  = ui.DefineSlot("list.bar", ui.Spec{Fg: ui.Text, Bg: ui.Fill, Tone: ui.Accent})
	slotSection = ui.DefineSlot("list.section", ui.Spec{Fg: ui.Muted, Bg: ui.Rest})
)

// List is a virtual list: only the rows in view are asked for. Rows can be
// section headers, which the cursor skips and which stick to the top while
// their rows scroll under them. The focus bar glides between rows.
type List[T any] struct {
	behavior.List
	// Items is row i. Len is the number of rows.
	Items func(i int) T
	Len   func() int
	// Section reports a section header row and its title.
	Section func(i int) (string, bool)
	// Disabled reports a row the cursor skips that still draws.
	Disabled func(i int) bool
	// ID is the list's hit id. Rows get ID.Sub(i).
	ID hit.ID
	// Focused draws the selection with the focus bar and the stronger tint.
	Focused bool
	// Sticky keeps the header of the top section at the top.
	Sticky bool
	// Name is the ref an agent reads the list by. The behaviour's Label
	// gives the item labels it reads.
	Name string

	bar motion.Spring
}

func (l *List[T]) n() int {
	if l.Len == nil {
		return 0
	}
	return l.Len()
}

func (l *List[T]) skip(i int) bool {
	if l.Section != nil {
		if _, ok := l.Section(i); ok {
			return true
		}
	}
	return l.Disabled != nil && l.Disabled(i)
}

func (l *List[T]) wire() {
	if l.List.Skip == nil && (l.Section != nil || l.Disabled != nil) {
		l.List.Skip = l.skip
	}
}

// Update handles keys and the pointer, and returns the intent.
func (l *List[T]) Update(ev ui.Event) ui.Action {
	l.wire()
	return l.List.Update(ev, l.n())
}

// Jump puts the cursor on row i, or the next row it can land on.
func (l *List[T]) Jump(i int) {
	l.wire()
	l.List.Jump(i, l.n())
}

// Draw draws the rows in view into r. row draws one row's content: it gets
// the row's rect, the item and the row state, with the frame's context set
// to the row's ground and state, so parts inside it pick the right colours.
func (l *List[T]) Draw(f *ui.Frame, r cell.Rect, row func(f *ui.Frame, r cell.Rect, it T, st token.State)) {
	l.wire()
	if l.ID != 0 {
		f.Region(hit.Region{Rect: r, ID: l.ID, Kind: hit.Area})
	}
	n := l.n()
	l.Rect = r
	if n > 0 && l.skip(min(l.Cursor, n-1)) {
		l.List.Jump(l.Cursor, n)
	}
	l.Clamp(n)
	if l.Sticky && l.Section != nil && l.Offset > 0 && l.Cursor == l.Offset {
		l.Offset--
	}
	g := f.G
	first, count := l.Visible(n)
	l.glide(f, n)
	barRow := int(l.bar.Pos + 0.5)
	for k := range count {
		i := first + k
		y := r.Y + k
		rr := cell.Rect{X: r.X, Y: y, W: r.W, H: 1}
		if title, ok := l.section(i); ok {
			l.header(f, rr, title)
			continue
		}
		var st token.State
		if l.Disabled != nil && l.Disabled(i) {
			st |= token.Disabled
		}
		if i == l.Cursor {
			st |= token.Selected
			if l.Focused {
				st |= token.Focused
			}
		}
		id := l.ID.Sub(i)
		if l.ID != 0 && f.Hovered(id) {
			st |= token.Hover
		}
		f.FillSlot(rr, slotRow, st)
		if l.Focused && k == barRow && !f.Flat() {
			f.Set(r.X, y, f.Glyph.Bar, f.Style(slotRowBar, st|token.Selected|token.Focused))
		}
		if l.ID != 0 {
			f.Region(hit.Region{Rect: rr, ID: id, Kind: hit.Row, Cursor: hit.CursorPointer, Index: i})
		}
		if l.Items != nil && row != nil {
			prev := f.On(g, f.S|st)
			row(f, rr, l.Items(i), st)
			f.Restore(prev)
		}
	}
	if l.Sticky && l.Section != nil && count > 0 {
		if _, ok := l.section(first); !ok {
			for i := first - 1; i >= 0; i-- {
				if title, ok := l.section(i); ok {
					l.header(f, cell.Rect{X: r.X, Y: r.Y, W: r.W, H: 1}, title)
					break
				}
			}
		}
	}
	if f.Reporting() {
		l.report(f, r, first, count)
	}
}

func (l *List[T]) section(i int) (string, bool) {
	if l.Section == nil {
		return "", false
	}
	return l.Section(i)
}

func (l *List[T]) header(f *ui.Frame, r cell.Rect, title string) {
	st := f.Style(slotSection, 0)
	f.Fill(r, st)
	f.TextCut(r.X+2, r.Y, title, st, r.W-4)
}

func (l *List[T]) glide(f *ui.Frame, n int) {
	target := float64(l.Cursor - l.Offset)
	if l.bar.Stiffness == 0 || f.Motion != motion.Full || n == 0 {
		l.bar = motion.NewSpring(motion.Snappy, target)
		return
	}
	if l.bar.Target != target {
		l.bar.Target = target
	}
	l.bar.Update(f.Now)
	if at, ok := l.bar.NextCell(f.Now, 1); ok {
		f.Wake(at)
	}
}
