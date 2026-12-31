package app

import (
	"strings"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"tuios.dev/vt"
)

type copyRows interface {
	rowCount() int
	rowCells(i int) []uv.Cell
	rowMore(i int) bool
}

type copyGrid struct {
	cm      terminal.CopyMode
	src     copyRows
	padding map[int]bool
	w, h    int
	offset  int
	fit     bool
}

func (g *copyGrid) visible() int {
	if g.fit {
		return min(g.h, g.src.rowCount())
	}
	return g.h
}

func (g *copyGrid) top() int { return g.ScrollbackLen() - g.offset }

func (g *copyGrid) screenRow(y int) int { return g.ScrollbackLen() + y }

func (g *copyGrid) Text() terminal.CopyText { return g }

func (g *copyGrid) ScrollbackLen() int { return max(g.src.rowCount()-g.h, 0) }

func (g *copyGrid) ScrollbackLine(i int) uv.Line { return g.src.rowCells(i) }

func (g *copyGrid) SearchScrollback(from, end int, query string, caseSensitive bool, fn func(line, startCol, endCol int) bool) {
	if query == "" {
		return
	}
	m := vt.NewPreviewMatcher(query, caseSensitive)
	var line []uv.Cell
	cell := func(x int) *uv.Cell { return &line[x] }
	for i := max(from, 0); i < min(end, g.ScrollbackLen()); i++ {
		line = g.src.rowCells(i)
		if !m.Match(i, len(line), g.w, cell, fn) {
			return
		}
	}
}

func (g *copyGrid) AppendScrollbackSelection(buf *strings.Builder, fromLine, fromCol, endLine, endCol int) {
	fromLine = max(fromLine, 0)
	endLine = min(endLine, g.ScrollbackLen()-1)
	for i := fromLine; i <= endLine; i++ {
		lo, hi := 0, -1
		if i == fromLine {
			lo = fromCol
		}
		if i == endLine {
			hi = endCol
		}
		vt.WriteSelectedLine(buf, g.src.rowCells(i), lo, hi, i < endLine && g.src.rowMore(i), g.padding[i])
	}
}

func (g *copyGrid) ScrollbackGeneration() uint64 { return 1 }

func (g *copyGrid) CellAt(x, y int) *uv.Cell {
	cells := g.src.rowCells(g.screenRow(y))
	if x < 0 || x >= len(cells) {
		return nil
	}
	return &cells[x]
}

func (g *copyGrid) Width() int { return g.w }

func (g *copyGrid) Height() int { return g.h }

func (g *copyGrid) wraps(i int) (bool, bool) {
	if i < 0 || i >= g.src.rowCount() {
		return false, true
	}
	return g.src.rowMore(i), true
}

func (g *copyGrid) RowSoftWrapped(y int) (bool, bool) { return g.wraps(g.screenRow(y)) }

func (g *copyGrid) ScrollbackSoftWrapped(i int) (bool, bool) { return g.wraps(i) }

func (g *copyGrid) RowPadded(y int) bool { return g.padding[g.screenRow(y)] }

func (g *copyGrid) ScrollbackPadded(i int) bool { return g.padding[i] }

func (g *copyGrid) ScrollOffset() int { return g.offset }

func (g *copyGrid) SetScrollOffset(offset int) {
	g.offset = max(min(offset, g.ScrollbackLen()), 0)
}

func (g *copyGrid) ViewHeight() int { return g.visible() }

func (g *copyGrid) ContentHeight() int { return g.visible() }

func (g *copyGrid) LastContentRow() int { return g.visible() - 1 }

func (g *copyGrid) LastContentCol() int { return g.w - 1 }
