package vt

import (
	"image/color"
	"slices"
	"strings"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	kcell "tuios.dev/cell"
)

// RowMap keeps the ids that the styles of one screen take in one cell table,
// so copying a row costs a slice lookup a cell. Keep one per screen and table.
// The zero value is ready to use.
type RowMap struct {
	tab    *kcell.Table
	gen    uint32
	src    *grid
	srcGen uint32
	styles []uint32
}

func (m *RowMap) on(tab *kcell.Table, g *grid) {
	if m.tab != tab || m.gen != tab.Gen() || m.src != g || m.srcGen != g.tabGen {
		m.tab, m.gen, m.src, m.srcGen = tab, tab.Gen(), g, g.tabGen
		clear(m.styles)
	}
}

func (m *RowMap) style(t *cellTables, id uint16) uint16 {
	if id == 0 {
		return 0
	}
	if int(id) < len(m.styles) {
		if v := m.styles[id]; v != 0 {
			return uint16(v - 1)
		}
	} else {
		m.styles = slices.Grow(m.styles, len(t.styles)-len(m.styles))[:max(len(t.styles), int(id)+1)]
	}
	s := &t.styles[id]
	out := CellStyle(m.tab, &s.style, &s.link)
	m.styles[id] = uint32(out) + 1
	return out
}

// CellStyle returns the id in tab of the style s with the hyperlink l.
func CellStyle(tab *kcell.Table, s *uv.Style, l *uv.Link) uint16 {
	if *s == (uv.Style{}) && l.URL == "" {
		return 0
	}
	cs := kcell.Style{
		Fg:        CellColor(s.Fg),
		Bg:        CellColor(s.Bg),
		Ul:        CellColor(s.UnderlineColor),
		Attrs:     kcell.Attr(s.Attrs),
		Underline: kcell.Underline(s.Underline),
	}
	if l.URL != "" {
		cs.Link = tab.Link(l.URL, LinkParamID(l.Params))
	}
	return tab.Style(cs)
}

// CellColor packs c. nil is the default colour. A colour that is not one of
// the ansi kinds packs as its RGB value.
func CellColor(c color.Color) kcell.Color {
	switch v := c.(type) {
	case nil:
		return kcell.Default
	case ansi.BasicColor:
		return kcell.ANSI(uint8(v))
	case ansi.IndexedColor:
		return kcell.Index(uint8(v))
	case ansi.RGBColor:
		return kcell.RGB(v.R, v.G, v.B)
	case color.RGBA:
		return kcell.RGB(v.R, v.G, v.B)
	}
	r, g, b, _ := c.RGBA()
	return kcell.RGB(uint8(r>>8), uint8(g>>8), uint8(b>>8))
}

// LinkParamID returns the id parameter of OSC 8 hyperlink params, or "".
func LinkParamID(params string) string {
	for p := range strings.SplitSeq(params, ":") {
		if v, ok := strings.CutPrefix(p, "id="); ok {
			return v
		}
	}
	return ""
}

func (g *grid) rowInto(dst []kcell.Cell, y int, tab *kcell.Table, m *RowMap) bool {
	if y < 0 || y >= len(g.rows) || len(dst) > g.width {
		return false
	}
	r := &g.rows[y]
	if !r.live {
		return false
	}
	m.on(tab, g)
	ext := min(g.ext[y], len(dst))
	var lastSrc, lastDst uint16
	for x, c := range r.cells[:ext] {
		if c.flags == 0 && c.w == 0 {
			var st uint16
			if c.style != 0 {
				if c.style == lastSrc {
					st = lastDst
				} else {
					st = m.style(&g.tab, c.style)
					lastSrc, lastDst = c.style, st
				}
			}
			dst[x] = kcell.Cell{Rune: c.r ^ runeBias, Style: st, Width: 1}
			continue
		}
		var st uint16
		if c.style != 0 {
			if c.style == lastSrc {
				st = lastDst
			} else {
				st = m.style(&g.tab, c.style)
				lastSrc, lastDst = c.style, st
			}
		}
		w := c.width()
		switch {
		case c.flags&cellNoText != 0:
			if w == 0 {
				dst[x] = kcell.Cell{Style: st}
			} else {
				dst[x] = kcell.Cell{Rune: ' ', Style: st, Width: uint8(w)}
			}
		case c.flags&cellGrapheme != 0:
			dst[x] = tab.TextCell(g.tab.clusters[c.r], max(w, 1), st)
		default:
			dst[x] = kcell.Cell{Rune: c.r ^ runeBias, Style: st, Width: uint8(max(w, 1))}
		}
	}
	for x := ext; x < len(dst); x++ {
		dst[x] = kcell.Blank
	}
	return true
}

// RowInto writes row y of the active screen into dst as cells whose ids are
// in tab, and reports whether the row holds anything. A row nothing has
// printed on reads as blank cells and leaves dst as it was. m keeps the
// style ids between calls.
func (e *Emulator) RowInto(dst []kcell.Cell, y int, tab *kcell.Table, m *RowMap) bool {
	return e.scr.buf.rowInto(dst, y, tab, m)
}
