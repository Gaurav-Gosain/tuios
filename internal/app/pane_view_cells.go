package app

import (
	"image"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	kcell "tuios.dev/cell"
	"tuios.dev/vt"

	"github.com/Gaurav-Gosain/tuios/internal/cellconv"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/pool"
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

func (p *markCells) ansi(prefix, suffix string) uint16 {
	s := prefix + "x" + suffix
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

func historyCell(c kcell.Cell, before []kcell.Cell) kcell.Cell {
	if c.Width > 0 || (len(before) > 0 && before[len(before)-1].Width > 1) {
		return c
	}
	return kcell.Cell{Rune: ' ', Width: 1, Style: c.Style}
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
	if cap(pd.viewLen) < n {
		pd.viewLen = make([]int, n)
	}
	lens := pd.viewLen[:n]
	for y := range n {
		line := canvas.Row(r.Min.Y + y)[r.Min.X : r.Min.X+cols]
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
					line[x] = historyCell(conv.cell(&src[x]), line[:x])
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
	var row func(int) []kcell.Cell
	var bare [][]paneBareSpan
	if m.Settings.Links == config.LinksAll {
		row = func(y int) []kcell.Cell { return canvas.Row(r.Min.Y + y)[r.Min.X : r.Min.X+cols] }
		bare = m.paneBareRows(w, &pd.bare, row, cols, n)
	}
	for y := range n {
		var spans []paneBareSpan
		if bare != nil {
			spans = bare[y]
		}
		pd.bare.apply(canvas.Row(r.Min.Y + y)[r.Min.X:r.Min.X+cols], spans)
	}
	var deco []bool
	if w.InCopyMode() || m.copyFlash != nil || m.linkHoverOn {
		if row == nil {
			row = func(y int) []kcell.Cell { return canvas.Row(r.Min.Y + y)[r.Min.X : r.Min.X+cols] }
		}
		deco = m.overlayRows(tab, pd, w, row, sbLen, n, cols)
	}
	if d.dim > 0 {
		for y := range n {
			line := canvas.Row(r.Min.Y + y)[r.Min.X : r.Min.X+cols][:lens[y]]
			if deco == nil {
				pd.dim.apply(line)
				continue
			}
			pd.dim.applyExcept(line, deco[y*cols:y*cols+len(line)])
		}
	}
	if d.fake {
		if row == nil {
			row = func(y int) []kcell.Cell { return canvas.Row(r.Min.Y + y)[r.Min.X : r.Min.X+cols] }
		}
		m.fakeCursorCell(tab, pd, w, row, n, cols)
	}
	if g := m.paneGround(); g.on() {
		for y := range n {
			paintRowGround(canvas.Row(r.Min.Y + y)[r.Min.X:r.Min.X+cols], tab, &canvas.fx.ground, g)
		}
	}
	if mark != nil {
		for y := range n {
			mark(r.Min.Y + y)
		}
	}
}

func (m *OS) overlayRows(tab *kcell.Table, pd *paneDraw, w *terminal.Window, row func(int) []kcell.Cell, sbLen, n, cols int) []bool {
	var grids copyGrids
	if w.InCopyMode() {
		grids = buildCopyGrids(w, w.Terminal, sbLen, n, cols)
		defer grids.release()
	}
	flash, band := m.copyFlashGrid(w, w.Terminal, sbLen, n, cols)
	if flash != nil {
		defer pool.PutHighlightGrid(flash)
	}
	run, hovering := m.linkHoverFor(w)
	if !w.InCopyMode() && flash == nil && !hovering {
		return nil
	}
	byID := hovering && run.Marked && linkParamID(run.Params) != ""
	marks := m.marks()
	pd.marks.on(tab)
	cursor, selection, match, search := pd.marks.style(marks.cursor), pd.marks.style(marks.selection), pd.marks.style(marks.match), pd.marks.style(marks.search)
	hover := pd.marks.style(linkHoverStyle())
	cx, cy := -1, -1
	if w.CopyModeVisible() {
		cx, cy = w.CopyMode.CursorX, w.CopyMode.CursorY
	}
	groundBg := m.terminalBg()
	if g := m.paneGround(); g.on() {
		groundBg = g.bg
	}
	lineSel := grids.inVisual && w.CopyMode.State != terminal.CopyModeVisualBlock
	if cap(pd.deco) < n*cols {
		pd.deco = make([]bool, n*cols)
	}
	deco := pd.deco[:n*cols]
	clear(deco)
	for y := range n {
		line := row(y)
		endX := cols - 1
		if lineSel && grids.visual != nil && grids.visual.HasRow(y) {
			endX = rowTextEnd(line, len(line))
		}
		for x := 0; x < len(line); {
			c := line[x]
			wd := max(int(c.Width), 1)
			style, hit := uint16(0), true
			switch {
			case x == cx && y == cy:
				style = cursor
			default:
				hit = false
			}
			if !hit && flash != nil && flash.Get(y, x) {
				st := tab.StyleOf(c.Style)
				bg := groundBg
				if st.Bg != 0 {
					bg = cellconv.ToColor(st.Bg)
				}
				if ls, lit := band.styleFor(x, y, c.Rune != ' ' && c.Rune != 0, bg); lit {
					style, hit = pd.marks.style(ls), true
				}
			}
			if !hit {
				hit = true
				switch {
				case grids.inVisual && grids.visual != nil && grids.visual.Get(y, x) && x <= endX:
					style = selection
				case !grids.inVisual && grids.current != nil && grids.current.Get(y, x):
					style = match
				case !grids.inVisual && grids.search != nil && grids.search.Get(y, x):
					style = search
				case hovering && (run.Contains(x, y) || (byID && hoverLinkIs(tab, c, run))):
					style = hover
				default:
					hit = false
				}
			}
			if hit {
				pd.marks.paint(line, x, style)
				for i := x; i < x+wd && i < len(line); i++ {
					deco[y*cols+i] = true
				}
			}
			x += wd
		}
	}
	return deco
}

func hoverLinkIs(tab *kcell.Table, c kcell.Cell, run PaneLink) bool {
	id := tab.StyleOf(c.Style).Link
	if id == 0 {
		return false
	}
	l := tab.LinkOf(id)
	return l.URI == run.URL && l.ID == linkParamID(run.Params)
}

func (m *OS) fakeCursorCell(tab *kcell.Table, pd *paneDraw, w *terminal.Window, row func(int) []kcell.Cell, n, cols int) {
	pos := w.Terminal.CursorPosition()
	if pos.Y < 0 || pos.Y >= n || pos.X < 0 || pos.X >= cols {
		return
	}
	line := row(pos.Y)
	x := 0
	for x < pos.X {
		x += max(int(line[x].Width), 1)
	}
	if x != pos.X {
		return
	}
	st := tab.StyleOf(line[x].Style)
	src := uv.Cell{Content: " ", Width: 1, Style: uv.Style{
		Fg:             cellconv.ToColor(st.Fg),
		Bg:             cellconv.ToColor(st.Bg),
		UnderlineColor: cellconv.ToColor(st.Ul),
		Attrs:          uint8(st.Attrs),
		Underline:      uv.Underline(st.Underline),
	}}
	var scratch uv.Cell
	pd.marks.on(tab)
	_, prefix, suffix := buildCellStyleCachedANSI(paneGroundCell(&scratch, &src, m.paneGround()), true)
	pd.marks.paint(line, x, pd.marks.ansi(prefix, suffix))
}
