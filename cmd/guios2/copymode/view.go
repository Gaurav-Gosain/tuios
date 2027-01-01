package copymode

import (
	"math"
	"slices"
	"strings"
	"unicode"

	"github.com/Gaurav-Gosain/mygo/v2/plugins/terminal"
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/keys"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
)

// Look is how copy mode shows its rows: the terminal's font, the height of
// a row, the width of a character, nil to work it out from the font, and the
// room around the rows.
type Look struct {
	Font       terminal.Font
	RowHeight  float32
	Cell       func() float32
	PadX, PadY float32
}

// CellWidth is the width of a character.
func (l Look) CellWidth() float32 {
	if l.Cell != nil {
		return l.Cell()
	}
	size := l.Font.Size
	if size == 0 {
		size = 13
	}
	return float32(math.Ceil(float64(size * advance)))
}

func (l Look) spacing() float32 {
	if l.Cell == nil || l.Font.Size <= 0 {
		return 0
	}
	return l.Cell() - l.Font.Size*advance
}

func (l Look) features() string {
	set := make([]string, 0, len(l.Font.Features))
	for _, f := range l.Font.Features {
		if off, ok := strings.CutPrefix(f, "-"); ok {
			f = off + "=0"
		}
		set = append(set, strings.TrimPrefix(f, "+"))
	}
	return strings.Join(set, ", ")
}

var (
	box    = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Overflow(s.Clip))
	status = s.Of(s.Direction(s.Horizontal), s.Gap(10), s.Align(s.Center), s.NoShrink(true), s.Padding(0, 2))
	chip   = s.Of(s.Padding(2, 8), s.Radius(6), s.Background(theme.AccentSoft), s.TextColor(theme.AccentText),
		s.FontSize(11), s.FontWeight(s.Semibold), s.SingleLine(true), s.NoShrink(true))
	note  = s.Of(s.FontSize(12), s.TextColor(theme.Text3), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0))
	where = s.Of(s.FontSize(11), s.FontFeatures("tnum"), s.TextColor(theme.Text3), s.SingleLine(true), s.NoShrink(true))
)

type client struct {
	m    *Mode
	done func(Effect)
}

func (c client) InsertText(text string, _ bool, _, _ int) { c.done(c.m.Text(text)) }
func (client) Compose(string, int, bool, int, int)        {}
func (client) EndComposition()                            {}
func (client) TextInputState() ui.TextInputState          { return ui.TextInputState{} }

const (
	advance = 0.6
	hintBar = 16
	hintGap = 4
)

// View shows m in the current parent and takes the keys typed in it. rows
// is how many rows fit. done hears each key's effect, after the view
// shows it.
func View(m *Mode, look Look, rows func() int, done func(Effect)) ui.Element {
	ver := ui.NewSignal(0)
	after := func(e Effect) {
		ver.Set(ver.Peek() + 1)
		if done != nil {
			done(e)
		}
	}
	ui.Watch(rows, func(n, _ int) {
		m.SetShown(n)
		ver.Set(ver.Peek() + 1)
	})
	rowH := look.RowHeight
	el := ui.Column().Style(box, s.Padding(look.PadY, look.PadX)).Label(locales.CopyModeLabel())
	el.TextClient(client{m, after})
	el.OnKey(func(k ui.KeyEvent) bool {
		if keys.TypesText(k.Mods, k.Key) {
			return false
		}
		if name, ok := keys.KeyString(k.Mods, k.Key); ok {
			after(m.Key(name))
		}
		return true
	})
	pressed := false
	el.OnPointer(func(p ui.PointerEvent) {
		switch {
		case p.Kind == ui.PointerPress && p.Button == 0:
			pressed = true
		case p.Kind == ui.PointerMove && pressed:
		default:
			pressed = pressed && p.Kind != ui.PointerRelease && p.Kind != ui.PointerCancel
			return
		}
		y := int(math.Floor(float64((p.Y - look.PadY) / rowH)))
		x := int(math.Floor(float64((p.X - look.PadX) / look.CellWidth())))
		m.Point(y, x, p.Kind == ui.PointerMove)
		after(Effect{})
	})
	c := ui.Current()
	el.Children(func() {
		ui.Dynamic(func() {
			ver.Get()
			if m.on != nil {
				m.on.ver.Get()
			}
			dark := c.Theme().Dark
			th := terminal.LightTheme()
			if dark {
				th = terminal.DarkTheme()
			}
			m.restyle(th, dark)
			light, darkPal := theme.Palettes(theme.Hue.Get())
			pal := &light
			if dark {
				pal = &darkPal
			}
			rowStyle := s.Of(s.Font(look.Font.Family), s.FontSize(look.Font.Size), s.Height(rowH), s.NoShrink(true), s.SingleLine(true), s.FontFeatures(look.features()),
				s.FixedLineHeight(rowH), s.LetterSpacing(look.spacing()))
			for y := m.top; y < min(m.top+m.shown, len(m.rows)); y++ {
				ui.Spans(m.rowSpans(y, th, pal)).Style(rowStyle)
			}
			line := s.Height(rowH + 6)
			if m.on == nil {
				ui.Spacer()
			} else {
				line = s.Of(s.Position(s.Absolute), s.Left(look.PadX), s.Right(look.PadX), s.Bottom(hintGap), s.Height(hintBar), s.Background(theme.Pane))
			}
			if m.on != nil && m.message == "" {
				return
			}
			ui.Row().Style(status, line).Children(func() {
				mode := ui.Text(m.modeName()).Style(chip)
				if m.on != nil {
					mode.Style(s.Padding(0, 8))
				}
				switch {
				case m.searching:
					prompt := "/"
					if m.back {
						prompt = "?"
					}
					ui.Text(prompt+m.editing+"▏").Style(s.Font(look.Font.Family), s.FontSize(12.5), s.TextColor(theme.Text))
				case m.message != "":
					ui.Text(m.message).Style(note)
				}
				ui.Spacer()
				if m.hints == nil {
					ui.Text(locales.CopyModeWhere(m.cy+1, len(m.rows), m.cx+1)).Style(where)
				}
			})
		})
	})
	return el
}

func (m *Mode) modeName() string {
	switch m.visual {
	case visualChar:
		return locales.CopyModeVisual()
	case visualLine:
		return locales.CopyModeVisualLine()
	case visualBlock:
		return locales.CopyModeVisualBlock()
	}
	if m.hints != nil {
		return locales.CopyModeHints()
	}
	return locales.CopyModeNormal()
}

func (m *Mode) hits(row []rune) []bool {
	q := []rune(m.query)
	hit := make([]bool, len(row)+1)
	if len(q) == 0 {
		return hit
	}
	fold := strings.ToLower(m.query) == m.query
	for x := 0; x+len(q) <= len(row); x++ {
		ok := true
		for i, r := range q {
			ch := row[x+i]
			if fold {
				ch = unicode.ToLower(ch)
			}
			if ch != r {
				ok = false
				break
			}
		}
		if ok {
			for i := range q {
				hit[x+i] = true
			}
		}
	}
	return hit
}

const (
	plain = iota
	found
	picked
	cursor
)

func (m *Mode) rowSpans(y int, th *terminal.Theme, pal *theme.Palette) []ui.Span {
	row := m.rows[y]
	if m.hints != nil {
		return m.hintSpans(y, th, pal)
	}
	looks := [...][]s.Attr{
		found:  {s.Background(pal.AccentSoft)},
		cursor: {s.Background(pal.Accent), s.TextColor(pal.AccentInk)},
	}
	from, to, sel := m.span(y)
	hit := m.hits(row)
	selBg, selFg := th.Selection, th.SelectionText
	if selBg == (s.Color{}) {
		selBg = th.Foreground.Alpha(0.33)
	}
	pickedLook := []s.Attr{s.Background(selBg)}
	if selFg != (s.Color{}) {
		pickedLook = append(pickedLook, s.TextColor(selFg))
	}
	kind := func(x int) int {
		switch {
		case y == m.cy && x == m.cx:
			return cursor
		case sel && x >= from && x < to:
			return picked
		case x < len(row) && hit[x]:
			return found
		}
		return plain
	}
	var rowSt []cellStyle
	if y < len(m.styles) {
		rowSt = m.styles[y]
	}
	cell := func(x int) cellStyle {
		if x < len(rowSt) {
			return rowSt[x]
		}
		return cellStyle{}
	}
	n := len(row)
	if y == m.cy {
		n = max(n, m.cx+1)
	}
	var spans []ui.Span
	for x := 0; x < n; {
		k, cs := kind(x), cell(x)
		end := x + 1
		for end < n && kind(end) == k && cell(end) == cs {
			end++
		}
		var b strings.Builder
		for i := x; i < end; i++ {
			if i < len(row) {
				b.WriteRune(row[i])
			} else {
				b.WriteByte(' ')
			}
		}
		over := looks[k]
		if k == picked {
			over = pickedLook
		}
		spans = append(spans, cs.span(b.String(), th.Foreground, th.Background, over...))
		x = end
	}
	if len(spans) == 0 {
		spans = []ui.Span{{Text: " "}}
	}
	return spans
}

func (m *Mode) hintSpans(y int, th *terminal.Theme, pal *theme.Palette) []ui.Span {
	row := m.rows[y]
	base := s.TextColor(th.Foreground)
	var spans []ui.Span
	x := 0
	for _, h := range m.hints {
		at := slices.IndexFunc(h.at, func(c stretch) bool { return c.y == y })
		if at < 0 {
			continue
		}
		c, used := h.at[at], 0
		for _, before := range h.at[:at] {
			used += before.n
		}
		name := h.label[min(used, len(h.label)):]
		if c.x > x {
			spans = append(spans, ui.Span{Text: string(row[x:c.x]), Style: base})
		}
		if strings.HasPrefix(h.label, m.on.typed) {
			n := min(len(name), c.n)
			if n > 0 {
				spans = append(spans, ui.Span{Text: name[:n], Style: s.Of(s.Background(pal.Accent), s.TextColor(pal.AccentInk), s.FontWeight(s.Bold))})
			}
			spans = append(spans, ui.Span{Text: string(row[c.x+n : c.x+c.n]), Style: s.Of(base, s.Background(pal.AccentSoft))})
		} else {
			spans = append(spans, ui.Span{Text: string(row[c.x : c.x+c.n]), Style: base})
		}
		x = c.x + c.n
	}
	if x < len(row) {
		spans = append(spans, ui.Span{Text: string(row[x:]), Style: base})
	}
	if len(spans) == 0 {
		spans = []ui.Span{{Text: " "}}
	}
	return spans
}
