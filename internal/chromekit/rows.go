package chromekit

import (
	"image/color"
	"strings"

	"sync"

	cell "tuios.dev/cell"

	"github.com/Gaurav-Gosain/tuios/internal/cellconv"
	"github.com/charmbracelet/x/ansi"
)

// RowState is what a list row is at this moment.
type RowState struct {
	Cursor  bool // the row is the list's cursor
	Focused bool // the list has the keyboard
	Hover   bool // the pointer is over the row
}

// Ground is the fill a row in state st draws on, for a list whose resting
// rows sit on base. The cursor always wins over the pointer: a row carrying
// both would read as a third state that means nothing.
func (p Palette) Ground(st RowState, base color.Color) color.Color {
	switch {
	case st.Cursor && st.Focused:
		return p.RowSel
	case st.Cursor:
		return p.RowSelQuiet
	case st.Hover:
		return p.Hover
	}
	return base
}

// Row finishes a list row: pads content to width on the row's ground and, at
// 16 colours, applies the attribute that stands in for the ground there.
// content is the row as the caller drew it on p.Ground(st, base).
func (p Palette) Row(content string, width int, st RowState, base color.Color) string {
	row := Fill(content, width, p.Ground(st, base))
	if p.Depth != Depth16 {
		return row
	}
	switch {
	case st.Cursor && st.Focused:
		return restyleRow(row, width, 0, reverseCell)
	case st.Cursor, st.Hover:
		return restyleRow(row, width, 0, underlineCell)
	}
	return row
}

// Mark applies the 16-colour cursor attributes to a span that is not a whole
// row, such as the rail's cursor cell or a tab: reverse video for the focused
// cursor and an underline for a quiet one. At other depths the span is
// returned as it is, since its ground already carries the state.
func (p Palette) Mark(span string, st RowState) string {
	fn := p.MarkCell(st)
	if fn == nil || span == "" {
		return span
	}
	return restyleRow(span, ansi.StringWidth(span), 0, fn)
}

// MarkCell is Mark for a caller that draws cells: the function that gives
// one cell, showing text, the 16-colour attribute of st. It is nil at other
// depths, and for a state with no cursor and no hover.
func (p Palette) MarkCell(st RowState) func(text string, s *cell.Style) {
	switch {
	case p.Depth != Depth16:
		return nil
	case st.Cursor && st.Focused:
		return reverseCell
	case st.Cursor, st.Hover:
		return underlineCell
	}
	return nil
}

// CursorText underlines the text of a cursor row, from cell skip on, in the
// cursor's colour: the accent for the focused cursor and FgMute for an
// unfocused one. The focused cursor's text is bold too. It is for the depths where the ground carries the state,
// since a ground can all but vanish: a see-through terminal shows its
// wallpaper through a row painted one step off the rail's own ground. At 16
// colours the span is returned as it is, because Mark already draws the
// cursor in attributes there. Cells that are underlined already keep their
// own underline, so a name the row style marks keeps its colour.
func (p Palette) CursorText(span string, st RowState, skip int) string {
	if p.Depth == Depth16 || !st.Cursor || span == "" {
		return span
	}
	ink := cellconv.Color(p.FgMute)
	if st.Focused {
		ink = cellconv.Color(p.Accent)
	}
	return restyleRow(span, ansi.StringWidth(span), skip, func(text string, s *cell.Style) {
		if strings.TrimSpace(text) == "" || s.Underline != cell.NoUnderline {
			return
		}
		s.Underline = cell.SingleUnderline
		s.Ul = ink
		if st.Focused {
			s.Attrs |= cell.Bold
		}
	})
}

func reverseCell(_ string, s *cell.Style) {
	s.Fg, s.Bg = cell.Default, cell.Default
	s.Attrs |= cell.Reverse
	s.Attrs &^= cell.Faint
}

func underlineCell(text string, s *cell.Style) {
	if strings.TrimSpace(text) == "" {
		return
	}
	s.Underline = cell.SingleUnderline
}

var rowCells struct {
	sync.Mutex
	buf  *cell.Buffer
	line cellconv.Renderer
	out  []byte
}

func restyleRow(s string, width, skip int, fn func(text string, s *cell.Style)) string {
	if width <= 0 {
		return s
	}
	r := &rowCells
	r.Lock()
	defer r.Unlock()
	if r.buf == nil {
		r.buf = cell.NewBuffer(width, 1, nil)
	}
	if r.buf.Tab.Styles() > 4096 {
		r.buf.Tab.Reset()
	}
	r.buf.Resize(width, 1)
	r.buf.Clear()
	r.buf.Parse(0, 0, s, 0)
	tab := r.buf.Tab
	row := r.buf.Row(0)
	for x := skip; x < len(row); x++ {
		c := &row[x]
		if c.Width == 0 {
			continue
		}
		st := tab.StyleOf(c.Style)
		fn(tab.Text(*c), &st)
		c.Style = tab.Style(st)
	}
	r.out = r.line.AppendLine(r.out[:0], tab, row)
	return string(r.out)
}
