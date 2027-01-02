package app

import (
	uv "github.com/charmbracelet/ultraviolet"
	kcell "tuios.dev/cell"
	"tuios.dev/vt"

	"github.com/Gaurav-Gosain/tuios/internal/cellconv"
)

type uvCells struct {
	tab    *kcell.Table
	gen    uint32
	styles map[uvStyleKey]uint16
}

type uvStyleKey struct {
	style uv.Style
	link  uv.Link
}

func (u *uvCells) on(tab *kcell.Table) *uvCells {
	if u.tab != tab || u.gen != tab.Gen() {
		u.tab, u.gen = tab, tab.Gen()
		clear(u.styles)
	}
	if u.styles == nil {
		u.styles = make(map[uvStyleKey]uint16, 64)
	}
	return u
}

func (u *uvCells) row(dst []kcell.Cell, src uv.Line) {
	for x := range dst {
		if x < len(src) {
			dst[x] = u.cell(&src[x])
		} else {
			dst[x] = kcell.Blank
		}
	}
}

func (u *uvCells) cell(c *uv.Cell) kcell.Cell {
	if c == nil {
		return kcell.Blank
	}
	if c.Width == 0 && c.Content == "" {
		return kcell.Cell{Style: u.style(&c.Style, &c.Link)}
	}
	st := u.style(&c.Style, &c.Link)
	content := c.Content
	if content == "" {
		content = " "
	}
	w := max(c.Width, 1)
	if len(content) == 1 && content[0] >= 0x20 && content[0] < 0x7f {
		return kcell.Cell{Rune: uint32(content[0]), Style: st, Width: uint8(w)}
	}
	return u.tab.TextCell(content, w, st)
}

func (u *uvCells) style(s *uv.Style, l *uv.Link) uint16 {
	if *s == (uv.Style{}) && l.URL == "" {
		return 0
	}
	key := uvStyleKey{*s, *l}
	if id, ok := u.styles[key]; ok {
		return id
	}
	id := vt.CellStyle(u.tab, s, l)
	if len(u.styles) > 1<<14 {
		clear(u.styles)
	}
	u.styles[key] = id
	return id
}

func (u *uvCells) toUV(c kcell.Cell) uv.Cell {
	st := u.tab.StyleOf(c.Style)
	out := uv.Cell{Width: int(c.Width), Style: uv.Style{
		Fg:             cellconv.ToColor(st.Fg),
		Bg:             cellconv.ToColor(st.Bg),
		UnderlineColor: cellconv.ToColor(st.Ul),
		Attrs:          uint8(st.Attrs),
		Underline:      uv.Underline(st.Underline),
	}}
	if st.Link != 0 {
		l := u.tab.LinkOf(st.Link)
		out.Link.URL = l.URI
		if l.ID != "" {
			out.Link.Params = "id=" + l.ID
		}
	}
	if c.Width > 0 {
		out.Content = u.tab.Text(c)
	}
	return out
}

type markerWatch struct {
	tab  *kcell.Table
	gen  uint32
	next uint32
	held bool
}

func (w *markerWatch) holds(tab *kcell.Table) bool {
	if w.tab != tab || w.gen != tab.Gen() {
		*w = markerWatch{tab: tab, gen: tab.Gen()}
	}
	for !w.held {
		s := tab.ClusterOf(w.next)
		if s == "" && tab.ClusterOf(w.next+1) == "" {
			return false
		}
		w.held = vt.IsSixelMarker(s)
		w.next++
	}
	return true
}

func (c *frameCanvas) marker(cell *kcell.Cell) (string, bool) {
	if cell.Flags&kcell.FlagCluster == 0 {
		return "", false
	}
	s := c.Tab.ClusterOf(cell.Rune)
	return s, vt.IsSixelMarker(s)
}

func uvStyle(s *uv.Style) kcell.Style {
	return kcell.Style{
		Fg:        cellconv.Color(s.Fg),
		Bg:        cellconv.Color(s.Bg),
		Ul:        cellconv.Color(s.UnderlineColor),
		Attrs:     kcell.Attr(s.Attrs),
		Underline: kcell.Underline(s.Underline),
	}
}
