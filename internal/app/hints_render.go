package app

import (
	"image"
	"image/color"
	"strings"

	kcell "tuios.dev/cell"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	uv "github.com/charmbracelet/ultraviolet"
)

func (m *OS) hintsInk() color.Color {
	if theme.Current() == nil && m.host.fg != nil {
		return m.host.fg
	}
	return theme.TerminalFg()
}

func (m *OS) applyHints(canvas *frameCanvas, id string, grounds *frameGrounds) {
	h := m.hints
	if h == nil {
		return
	}
	var p *hintsPane
	for _, q := range h.panes {
		if q.windowID == id {
			p = q
			break
		}
	}
	if p == nil {
		return
	}
	if m.hintsFocused() == nil {
		m.CloseHints()
		return
	}
	window := m.hintsPaneWindow(p)

	pal := theme.UIPtr()
	paneBg := grounds[surfacePane].bg
	ground := paneBg
	if isNilColor(ground) {
		ground = m.terminalBg()
	}
	ink := m.hintsInk()
	faintOnly := theme.Depth() == chromekit.Depth16

	labelBg, labelFg := pal.Accent, pal.PillFg
	matchFg := chromekit.Readable(pal.Warning, ground)
	typedFg := chromekit.Readable(pal.Accent, ground)

	rect := paneContentRect(window)
	area := canvas.Bounds()
	if v := m.sessionView; v.on {
		rect = rect.Add(image.Pt(v.dx, v.dy))
		area = area.Intersect(v.clip)
	}
	conv := m.uvCells.on(canvas.Tab)
	for y := range p.h {
		cy := rect.Min.Y + y
		if cy < area.Min.Y || cy >= area.Max.Y || cy >= canvas.H {
			continue
		}
		line := canvas.Row(cy)
		labelled := false
		for x := range p.w {
			cx := rect.Min.X + x
			if cx < area.Min.X || cx >= area.Max.X || cx >= len(line) {
				continue
			}
			uc := p.cells[y][x]
			cell := &uc
			if m.hintsCell(cell, p, h, y, x, hintsInks{paneBg, labelFg, labelBg, typedFg, matchFg, ink, ground}, faintOnly) {
				labelled = true
			}
			line[cx] = conv.cell(cell)
		}
		if labelled {
			fixHintsWideCells(line, rect.Min.X, rect.Min.X+p.w)
		}
	}
}

type hintsInks struct {
	paneBg, labelFg, labelBg, typedFg, matchFg, ink, ground color.Color
}

func (m *OS) hintsCell(cell *uv.Cell, p *hintsPane, h *hintsState, y, x int, k hintsInks, faintOnly bool) bool {
	paneBg, labelFg, labelBg, typedFg, matchFg, ink, ground := k.paneBg, k.labelFg, k.labelBg, k.typedFg, k.matchFg, k.ink, k.ground
	{
		{
			if isNilColor(cell.Style.Bg) {
				cell.Style.Bg = paneBg
			}

			idx := y*p.w + x
			if r, ok := p.labelRune[idx]; ok {
				label := h.matches[p.labelOf[idx]].label
				if len(h.typed) == 0 || strings.HasPrefix(label, h.typed) {
					pos := x - h.matches[p.labelOf[idx]].labelAt.x
					cell.Content = string(r)
					cell.Width = 1
					cell.Style = uv.Style{Fg: labelFg, Bg: labelBg, Attrs: uv.AttrBold}
					if pos < len(h.typed) {
						cell.Style = uv.Style{Fg: typedFg, Bg: paneBg, Attrs: uv.AttrBold}
					}
					return true
				}
			}
			if cell.Content == "" && cell.Width == 0 {
				return false
			}
			if owner := p.owner[idx]; owner >= 0 && (h.typed == "" || strings.HasPrefix(h.matches[owner].label, h.typed)) {
				cell.Style.Fg = matchFg
				cell.Style.Attrs |= uv.AttrBold
				cell.Style.Attrs &^= uv.AttrFaint
				return false
			}
			if faintOnly {
				if st := uvStyle(&cell.Style); !faintIsInvisible(&st) {
					cell.Style.Attrs |= uv.AttrFaint
				}
				return false
			}
			cell.Style.Fg = h.dimFg(cell.Style.Fg, cell.Style.Bg, ink, ground)
		}
	}
	return false
}

func (h *hintsState) dimFg(fg, bg, ink, ground color.Color) color.Color {
	from := fg
	if isNilColor(from) {
		from = ink
	}
	to := bg
	if isNilColor(to) {
		to = ground
	}
	key := [2]uint32{packColor8(from), packColor8(to)}
	if c, ok := h.dimmed[key]; ok {
		return c
	}
	if h.dimmed == nil {
		h.dimmed = make(map[[2]uint32]color.Color)
	}
	c := chromekit.MixColors(from, to, float64(h.dim)/100)
	h.dimmed[key] = c
	return c
}

func fixHintsWideCells(line []kcell.Cell, from, to int) {
	to = min(to, len(line))
	for x := max(from, 0); x < to; x++ {
		c := &line[x]
		switch {
		case c.Width > 1:
			whole := x+int(c.Width) <= to
			for k := 1; whole && k < int(c.Width); k++ {
				if line[x+k].Width != 0 {
					whole = false
				}
			}
			if !whole {
				*c = kcell.BlankStyle(c.Style)
			}
		case c.Width == 0:
			owned := false
			for k := 1; k <= 3 && x-k >= from; k++ {
				p := line[x-k]
				if p.Width > 1 && int(p.Width) > k {
					owned = true
					break
				}
				if p.Width != 0 {
					break
				}
			}
			if !owned {
				*c = kcell.BlankStyle(c.Style)
			}
		}
	}
}
