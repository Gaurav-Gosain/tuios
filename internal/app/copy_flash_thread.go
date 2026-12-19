package app

import (
	"github.com/Gaurav-Gosain/tuios/internal/cellconv"
	"github.com/Gaurav-Gosain/tuios/internal/pool"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	uv "github.com/charmbracelet/ultraviolet"
)

type copyFlashSpan struct{ lo, hi int }

// CockpitCopyFlash starts the sweep over the selection of copy mode over the
// thread, from start to end: whole rows for line, the columns of start and
// end on each row for block. Input calls it for a yank, before copy mode
// ends and its rows go.
func (m *OS) CockpitCopyFlash(start, end terminal.Position, line, block bool) {
	q := m.threadCopy()
	if q == nil {
		return
	}
	top, spans := ckCopySpans(q.rows, q.w, start, end, line, block)
	m.noteThreadCopyFlash(q.key, top, spans)
}

func ckCopySpans(rows []ckCopyRow, w int, start, end terminal.Position, line, block bool) (int, []copyFlashSpan) {
	if start.Y > end.Y || start.Y == end.Y && start.X > end.X {
		start, end = end, start
	}
	x0, x1 := min(start.X, end.X), max(start.X, end.X)
	top := max(start.Y, 0)
	var spans []copyFlashSpan
	for y := top; y <= min(end.Y, len(rows)-1); y++ {
		a, b := 0, w-1
		switch {
		case block:
			a, b = x0, x1
		case !line:
			if y == start.Y {
				a = start.X
			}
			if y == end.Y {
				b = end.X
			}
		}
		first, last := ckCellsTextSpan(rows[y].cells)
		if !block {
			a = max(a, first)
		}
		spans = append(spans, copyFlashSpan{lo: a, hi: min(b, last)})
	}
	return top, spans
}

func ckCellsTextSpan(cells []uv.Cell) (first, last int) {
	first, last = len(cells), -1
	for x := range cells {
		c := &cells[x]
		if c.Width == 0 || c.Content == "" || c.Content == " " {
			continue
		}
		first = min(first, x)
		last = max(last, x+c.Width-1)
	}
	return first, last
}

func (m *OS) noteCodeCopyFlash(t *agentThread, key string) {
	if t == nil || len(t.lines) != len(t.body) || t.viewW <= 0 {
		return
	}
	top := -1
	var spans []copyFlashSpan
	for i, ln := range t.lines {
		if ln.code != key {
			if top >= 0 {
				break
			}
			continue
		}
		if top < 0 {
			top = i
		}
		spans = append(spans, copyFlashSpan{lo: ln.bgAt, hi: t.viewW - 1})
	}
	if top < 0 {
		return
	}
	m.noteThreadCopyFlash(t.key, top, spans)
}

func (m *OS) noteThreadCopyFlash(key string, top int, spans []copyFlashSpan) {
	lit := false
	for _, s := range spans {
		lit = lit || s.lo <= s.hi
	}
	if !lit {
		return
	}
	if m.noteCopyFlash(copyFlash{Thread: key, Start: terminal.Position{Y: top}, Spans: spans}) {
		m.cockpitTouch()
	}
}

func (m *OS) drawThreadCopyFlash(c *ckCanvas, t *agentThread, x, y0, w, first, n int) {
	f := m.copyFlash
	if t == nil || f == nil || f.Thread != t.key || w <= 0 || n <= 0 {
		return
	}
	progress, ok := m.copyFlashClock()
	if !ok {
		return
	}
	grid := pool.GetHighlightGrid()
	defer pool.PutHighlightGrid(grid)
	grid.Init(n, w)
	for i, s := range f.Spans {
		row := f.Start.Y + i - first
		if row < 0 || row >= n {
			continue
		}
		for col := max(s.lo, 0); col <= s.hi && col < w; col++ {
			grid.Set(row, col)
		}
	}
	band, ok := m.copyFlashLight(grid, n, w, progress)
	if !ok {
		m.copyFlash = nil
		return
	}
	canvas := m.cockpitLook().canvas
	for row := range n {
		for col := range w {
			if !grid.Get(row, col) {
				continue
			}
			cx, cy := x+col, y0+row
			if cx < 0 || cy < 0 || cx >= c.w || cy >= c.h {
				continue
			}
			cell := &c.buf.Row(cy)[cx]
			if cell.Width == 0 {
				continue
			}
			st := c.tab.StyleOf(cell.Style)
			bg := cellconv.ToColor(st.Bg)
			if bg == nil {
				bg = canvas
			}
			if g, lit := band.ground(col, row, bg); lit {
				st.Bg = cellconv.Color(g)
				cell.Style = c.tab.Style(st)
			}
		}
	}
}
