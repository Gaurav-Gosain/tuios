package app

import (
	"image"

	"charm.land/lipgloss/v2"
	kcell "tuios.dev/cell"
	"tuios.dev/vt"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

type markCells struct {
	tab     *kcell.Table
	gen     uint32
	scratch *kcell.Buffer
	ids     map[string]uint16
	linked  map[[2]uint32]uint16
}

func (p *markCells) on(tab *kcell.Table) {
	if p.tab != tab || p.gen != tab.Gen() || len(p.linked) > 4096 {
		p.tab, p.gen = tab, tab.Gen()
		p.scratch = kcell.NewBuffer(2, 1, tab)
		p.ids, p.linked = make(map[string]uint16), make(map[[2]uint32]uint16)
	}
}

func (p *markCells) style(st lipgloss.Style) uint16 {
	s := renderStyledText(st, "x")
	if id, ok := p.ids[s]; ok {
		return id
	}
	p.scratch.Parse(0, 0, s, 0)
	id := p.scratch.Row(0)[0].Style
	p.ids[s] = id
	return id
}

func (p *markCells) withLink(style uint16, link uint32) uint16 {
	if link == 0 {
		return style
	}
	k := [2]uint32{uint32(style), link}
	if id, ok := p.linked[k]; ok {
		return id
	}
	st := p.tab.StyleOf(style)
	st.Link = link
	id := p.tab.Style(st)
	p.linked[k] = id
	return id
}

func (p *markCells) paint(row []kcell.Cell, x int, style uint16) {
	c := &row[x]
	c.Style = p.withLink(style, p.tab.StyleOf(c.Style).Link)
	for i := x + 1; i < x+max(int(c.Width), 1) && i < len(row) && row[i].Width == 0; i++ {
		row[i].Style = c.Style
	}
}

func rowTextEnd(row []kcell.Cell, n int) int {
	for i := min(n, len(row)) - 1; i >= 0; i-- {
		if c := row[i]; c.Width > 0 && c.Rune != 0 && c.Rune != ' ' {
			return i
		}
	}
	return len(row) - 1
}

func (m *OS) viewPaneRows(canvas *frameCanvas, d *directPane, pd *paneDraw, st rowStamper, r image.Rectangle, n, cols int, mark func(int)) {
	w := d.w
	tab := canvas.Tab
	sbLen := w.ScrollbackLen()
	w.HoldScrollAnchorAt(sbLen)
	off := w.ScrollbackOffset
	conv := m.uvCells.on(tab)
	row := func(y int) []kcell.Cell { return canvas.Row(r.Min.Y + y)[r.Min.X : r.Min.X+cols] }
	if cap(pd.viewLen) < n {
		pd.viewLen = make([]int, n)
	}
	lens := pd.viewLen[:n]
	for y := range n {
		line := row(y)
		lens[y] = cols
		if off > 0 && y < off {
			for x := range line {
				line[x] = kcell.Blank
			}
			lens[y] = 0
			if i := sbLen - off + y; i >= 0 && i < sbLen {
				src := vt.ClipHistoryRow(w.ScrollbackLine(i), cols)
				lens[y] = min(len(src), cols)
				for x := range lens[y] {
					line[x] = conv.cell(&src[x])
				}
			}
			continue
		}
		if !st.RowInto(line, y-off, tab, &pd.rows) {
			for x := range line {
				line[x] = kcell.Blank
			}
		}
	}
	pd.bare.on(tab)
	var bare [][]paneBareSpan
	if m.Settings.Links == config.LinksAll {
		bare = m.paneBareRows(w, &pd.bare, row, cols, n)
	}
	for y := range n {
		var spans []paneBareSpan
		if bare != nil {
			spans = bare[y]
		}
		pd.bare.apply(row(y), spans)
		if d.dim > 0 {
			pd.dim.apply(row(y)[:lens[y]])
		}
	}
	if w.InCopyMode() {
		m.copyMarkRows(tab, pd, w, row, lens, sbLen, n, cols)
	}
	for y := range n {
		mark(r.Min.Y + y)
	}
}

func (m *OS) copyMarkRows(tab *kcell.Table, pd *paneDraw, w *terminal.Window, row func(int) []kcell.Cell, lens []int, sbLen, n, cols int) {
	grids := buildCopyGrids(w, w.Terminal, sbLen, n, cols)
	defer grids.release()
	marks := m.marks()
	pd.marks.on(tab)
	cursor, selection, match, search := pd.marks.style(marks.cursor), pd.marks.style(marks.selection), pd.marks.style(marks.match), pd.marks.style(marks.search)
	cx, cy := -1, -1
	if w.CopyModeVisible() {
		cx, cy = w.CopyMode.CursorX, w.CopyMode.CursorY
	}
	lineSel := grids.inVisual && w.CopyMode.State != terminal.CopyModeVisualBlock
	for y := range n {
		line := row(y)
		endX := cols - 1
		if lineSel && grids.visual != nil && grids.visual.HasRow(y) {
			endX = rowTextEnd(line, lens[y])
		}
		for x := 0; x < len(line); {
			wd := max(int(line[x].Width), 1)
			switch {
			case x == cx && y == cy:
				pd.marks.paint(line, x, cursor)
			case grids.inVisual && grids.visual != nil && grids.visual.Get(y, x) && x <= endX:
				pd.marks.paint(line, x, selection)
			case !grids.inVisual && grids.current != nil && grids.current.Get(y, x):
				pd.marks.paint(line, x, match)
			case !grids.inVisual && grids.search != nil && grids.search.Get(y, x):
				pd.marks.paint(line, x, search)
			}
			x += wd
		}
	}
}
