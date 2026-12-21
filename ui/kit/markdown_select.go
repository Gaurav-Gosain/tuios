package kit

import (
	"strings"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/behavior"
	"tuios.dev/ui/token"
)

type mdPos struct{ y, x int }

func (p mdPos) before(q mdPos) bool { return p.y < q.y || p.y == q.y && p.x < q.x }

type mdSelect struct {
	a, b   mdPos
	on     bool
	press  behavior.Drag
	rows   map[int]string
	styles map[uint16]uint16
	tab    *cell.Table
	gen    uint32
}

func (s *mdSelect) span() (lo, hi mdPos) {
	if s.b.before(s.a) {
		return s.b, s.a
	}
	return s.a, s.b
}

// Selection is the text the person selected with the mouse, as drawn, and
// whether there is a selection.
func (m *Markdown) Selection() (string, bool) {
	if !m.sel.on {
		return "", false
	}
	lo, hi := m.sel.span()
	var b strings.Builder
	for y := lo.y; y <= hi.y; y++ {
		row := []rune(m.sel.rows[y])
		x0, x1 := 0, len(row)
		if y == lo.y {
			x0 = min(lo.x, len(row))
		}
		if y == hi.y {
			x1 = min(hi.x+1, len(row))
		}
		if y > lo.y {
			b.WriteByte('\n')
		}
		if x0 < x1 {
			b.WriteString(strings.TrimRight(string(row[x0:x1]), " "))
		}
	}
	return b.String(), true
}

// ClearSelection drops the selection.
func (m *Markdown) ClearSelection() { m.sel.on = false }

func (m *Markdown) posAt(x, y int) mdPos {
	v := m.view
	return mdPos{y: min(max(y-v.Y, 0), max(v.H-1, 0)) + m.first, x: min(max(x-v.X, 0), max(v.W-1, 0))}
}

func (m *Markdown) selectMouse(mo ui.Mouse) (ui.Action, bool) {
	v := m.view
	in := inside(v, mo.X, mo.Y)
	handled := ui.Action{Kind: ui.Handled}
	switch {
	case mo.Action == ui.Press && mo.Button == ui.Left && in:
		p := m.posAt(mo.X, mo.Y)
		m.sel.press.Press(mo.X, mo.Y)
		switch {
		case mo.Mod&ui.Shift != 0 && m.sel.on:
			m.sel.b = p
		case mo.Count == 2:
			m.selectWord(p)
		case mo.Count >= 3:
			m.sel.a, m.sel.b, m.sel.on = mdPos{p.y, 0}, mdPos{p.y, max(v.W-1, 0)}, true
		default:
			m.sel.a, m.sel.b, m.sel.on = p, p, false
			clear(m.sel.rows)
		}
		return handled, true
	case mo.Action == ui.Press:
		m.sel.on = false
		return ui.Action{}, false
	case mo.Action == ui.Motion && m.sel.press.Held:
		if !m.sel.press.Move(mo.X, mo.Y) {
			return handled, true
		}
		switch behavior.Edge(mo.Y, v.Y, v.Y+v.H) {
		case -1:
			m.scroll.By(-1)
		case 1:
			m.scroll.By(1)
		}
		m.sel.b = m.posAt(mo.X, mo.Y)
		m.sel.on = m.sel.a != m.sel.b
		return handled, true
	case mo.Action == ui.Release && m.sel.press.Release():
		return handled, true
	}
	return ui.Action{}, false
}

func (m *Markdown) selectWord(p mdPos) {
	row := []rune(m.sel.rows[p.y])
	if p.x >= len(row) || row[p.x] == ' ' {
		m.sel.a, m.sel.b, m.sel.on = p, p, false
		return
	}
	lo, hi := p.x, p.x
	for lo > 0 && row[lo-1] != ' ' {
		lo--
	}
	for hi+1 < len(row) && row[hi+1] != ' ' {
		hi++
	}
	m.sel.a, m.sel.b, m.sel.on = mdPos{p.y, lo}, mdPos{p.y, hi}, true
}

func (m *Markdown) keepRows(f *ui.Frame, v cell.Rect, first int) {
	if m.sel.rows == nil {
		m.sel.rows = make(map[int]string)
	}
	var b strings.Builder
	for sy := v.Y; sy < v.Y+v.H; sy++ {
		if sy < 0 || sy >= f.Buf.H {
			continue
		}
		b.Reset()
		row := f.Buf.Row(sy)
		for x := v.X; x < v.X+v.W && x < len(row); x++ {
			c := row[x]
			switch {
			case c.Continuation():
			case c.Flags != 0 || c.Rune == 0:
				b.WriteByte(' ')
			default:
				b.WriteRune(rune(c.Rune))
			}
		}
		m.sel.rows[sy-v.Y+first] = b.String()
	}
}

func (m *Markdown) drawSelection(f *ui.Frame, v cell.Rect, first int) {
	if !m.sel.on {
		return
	}
	if m.sel.styles == nil || m.sel.tab != f.Buf.Tab || m.sel.gen != f.Buf.Tab.Gen() {
		m.sel.styles = make(map[uint16]uint16)
		m.sel.tab, m.sel.gen = f.Buf.Tab, f.Buf.Tab.Gen()
	}
	bg := f.Buf.Tab.StyleOf(f.Style(ui.TextSelection, token.Selected|token.Focused)).Bg
	lo, hi := m.sel.span()
	clip := v.Intersect(f.ClipRect())
	for y := max(lo.y, first); y <= hi.y && y < first+v.H; y++ {
		sy := v.Y + y - first
		if sy < clip.Y || sy >= clip.Y+clip.H {
			continue
		}
		text := []rune(strings.TrimRight(m.sel.rows[y], " "))
		x0, x1 := 0, len(text)-1
		if y == lo.y {
			x0 = lo.x
		}
		if y == hi.y {
			x1 = min(x1, hi.x)
		}
		row := f.Buf.Row(sy)
		for x := max(x0, 0); x <= x1; x++ {
			sx := v.X + x
			if sx < clip.X || sx >= clip.X+clip.W {
				continue
			}
			old := row[sx].Style
			to, ok := m.sel.styles[old]
			if !ok {
				st := f.Buf.Tab.StyleOf(old)
				st.Bg = bg
				to = f.Buf.Tab.Style(st)
				m.sel.styles[old] = to
			}
			row[sx].Style = to
		}
		f.Buf.Touch(sy)
	}
}
