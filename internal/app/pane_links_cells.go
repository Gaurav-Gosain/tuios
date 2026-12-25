package app

import (
	uv "github.com/charmbracelet/ultraviolet"
	kcell "tuios.dev/cell"
	"tuios.dev/vt"

	"github.com/Gaurav-Gosain/tuios/internal/hints"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

type paneLinks struct {
	scan  linkScan
	bare  [][]paneBareSpan
	tab   *kcell.Table
	gen   uint32
	links map[uv.Link]uint32
	keep  map[uint32]uint32
	style map[[2]uint32]uint16
}

func (p *paneLinks) on(tab *kcell.Table) {
	if p.tab != tab || p.gen != tab.Gen() || len(p.style) > 4096 {
		p.tab, p.gen = tab, tab.Gen()
		p.links, p.keep, p.style = make(map[uv.Link]uint32), make(map[uint32]uint32), make(map[[2]uint32]uint16)
	}
}

func (p *paneLinks) hostLink(l uv.Link) uint32 {
	if id, ok := p.links[l]; ok {
		return id
	}
	var id uint32
	if u := vt.LinkURI(l.URL); u != "" && len(u) <= vt.MaxHostLinkURI {
		id = p.tab.Link(u, linkParamID(vt.LinkParams(l.Params)))
	}
	p.links[l] = id
	return id
}

func (p *paneLinks) cellLink(id uint32) uint32 {
	if v, ok := p.keep[id]; ok {
		return v
	}
	v := id
	if !frameLink(p.tab.LinkOf(id).URI) {
		v = 0
	}
	p.keep[id] = v
	return v
}

func (p *paneLinks) restyle(style uint16, link uint32) uint16 {
	k := [2]uint32{uint32(style), link}
	if id, ok := p.style[k]; ok {
		return id
	}
	st := p.tab.StyleOf(style)
	st.Link = link
	id := p.tab.Style(st)
	p.style[k] = id
	return id
}

func (p *paneLinks) apply(row []kcell.Cell, spans []paneBareSpan) {
	for x := 0; x < len(row); {
		c := &row[x]
		w := max(int(c.Width), 1)
		if spans == nil && c.Style == 0 {
			x += w
			continue
		}
		cur := p.tab.StyleOf(c.Style).Link
		link := uint32(0)
		if cur != 0 {
			link = p.cellLink(cur)
		}
		if link == 0 && spans != nil {
			if l := bareLinkFor(spans, x); l.URL != "" {
				link = p.hostLink(l)
			}
		}
		if cur != link {
			c.Style = p.restyle(c.Style, link)
			for i := x + 1; i < x+w && i < len(row) && row[i].Width == 0; i++ {
				row[i].Style = c.Style
			}
		}
		x += w
	}
}

func schemeIn(row []kcell.Cell, state *bool) {
	n := 0
	for x := 0; x < len(row); {
		c := row[x]
		var b byte
		if c.Flags == 0 && c.Width > 0 && c.Rune < 0x80 {
			b = byte(c.Rune)
		}
		switch {
		case b == ':':
			n = 1
		case b == '/' && n > 0:
			n++
			if n == 3 {
				*state = true
			}
		default:
			n = 0
		}
		x += max(int(c.Width), 1)
	}
}

func (m *OS) paneBareRows(w *terminal.Window, p *paneLinks, row func(y int) []kcell.Cell, maxX, maxY int) [][]paneBareSpan {
	var rules *hints.LinkRules
	if !m.Settings.LinkRules.Empty() {
		rules = m.Settings.LinkRules
	}
	cutAbove, cutBelow := paneRowWraps(w, -1), paneRowWraps(w, maxY-1)
	var bare [][]paneBareSpan
	found := false
	lineTop, scheme := 0, false
	for y := range maxY {
		schemeIn(row(y), &scheme)
		if !scheme && rules == nil && (lineTop != 0 || !cutAbove) && (y != maxY-1 || !cutBelow) {
			lineTop = -1
			continue
		}
		if lineTop < 0 {
			lineTop = y
			for lineTop > 0 && paneRowWraps(w, lineTop-1) {
				lineTop--
			}
		}
		if y+1 < maxY && paneRowWraps(w, y) {
			continue
		}
		if !found {
			found = true
			if cap(p.bare) < maxY {
				p.bare = make([][]paneBareSpan, maxY)
			}
			bare = p.bare[:maxY]
			clear(bare)
		}
		bare = appendBareSpans(bare, w, lineTop, y, maxX, maxY, rules, &p.scan)
		lineTop, scheme = y+1, false
	}
	return bare
}
