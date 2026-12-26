package app

import (
	"bytes"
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
	cm     terminal.CopyMode
	src    copyRows
	w, h   int
	offset int
	fit    bool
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
	fold := !caseSensitive
	q := query
	if fold {
		q = vt.FoldSearch(q)
	}
	qBytes := []byte(q)
	padSpaces := strings.ContainsRune(q, ' ')
	for i := max(from, 0); i < min(end, g.ScrollbackLen()); i++ {
		cells := g.src.rowCells(i)
		var text []byte
		var cellOfByte []int32
		var cols []int32
		add := func(content string, cw, col int) {
			if cw == 0 {
				return
			}
			k := int32(len(cols))
			cols = append(cols, int32(col))
			if content == "" {
				text = append(text, ' ')
				cellOfByte = append(cellOfByte, k)
				return
			}
			if fold {
				content = vt.FoldSearch(content)
			}
			text = append(text, content...)
			for range len(content) {
				cellOfByte = append(cellOfByte, k)
			}
		}
		for col, c := range cells {
			add(c.Content, c.Width, col)
		}
		nextCol := len(cells)
		if padSpaces {
			for ; nextCol < g.w; nextCol++ {
				add(" ", 1, nextCol)
			}
		}
		cols = append(cols, int32(nextCol))
		for at := 0; at <= len(text); {
			idx := bytes.Index(text[at:], qBytes)
			if idx < 0 {
				break
			}
			start := at + idx
			stop := start + len(qBytes)
			if !fn(i, int(cols[cellOfByte[start]]), int(cols[cellOfByte[stop-1]+1])) {
				return
			}
			at = stop
		}
	}
}

func (g *copyGrid) AppendScrollbackSelection(buf *strings.Builder, fromLine, fromCol, endLine, endCol int) {
	fromLine = max(fromLine, 0)
	endLine = min(endLine, g.ScrollbackLen()-1)
	for i := fromLine; i <= endLine; i++ {
		cells := g.src.rowCells(i)
		wraps := i < endLine && g.src.rowMore(i)
		lo := 0
		if i == fromLine {
			lo = fromCol
		}
		hi := len(cells) - 1
		if i == endLine && endCol >= 0 && endCol < hi {
			hi = endCol
		}
		if !wraps {
			last := len(cells) - 1
			for last >= 0 && (cells[last].Content == "" || cells[last].Content == " ") {
				last--
			}
			if hi > last {
				hi = last
			}
		}
		for lo > 0 && lo <= hi && cells[lo].Width == 0 && cells[lo].Content == "" && cells[lo-1].Width > 1 {
			lo--
		}
		covered := 0
		for x := lo; x <= hi; x++ {
			c := cells[x]
			if covered > 0 {
				covered--
				if c.Content == "" {
					continue
				}
			}
			if c.Content == "" {
				buf.WriteByte(' ')
				continue
			}
			buf.WriteString(c.Content)
			if c.Width > 1 {
				covered = c.Width - 1
			}
		}
		if !wraps {
			buf.WriteByte('\n')
		}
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

func (g *copyGrid) RowPadded(int) bool { return false }

func (g *copyGrid) ScrollbackPadded(int) bool { return false }

func (g *copyGrid) ScrollOffset() int { return g.offset }

func (g *copyGrid) SetScrollOffset(offset int) {
	g.offset = max(min(offset, g.ScrollbackLen()), 0)
}

func (g *copyGrid) ViewHeight() int { return g.visible() }

func (g *copyGrid) ContentHeight() int { return g.visible() }

func (g *copyGrid) LastContentRow() int { return g.visible() - 1 }

func (g *copyGrid) LastContentCol() int { return g.w - 1 }
