package app

import (
	uv "github.com/charmbracelet/ultraviolet"
	kcell "tuios.dev/cell"
)

func newTestCanvas(w, h int) *frameCanvas {
	return newFrameCanvas(kcell.NewTable(), nil, w, h)
}

func (c *frameCanvas) CellAt(x, y int) *uv.Cell {
	if x < 0 || y < 0 || x >= c.W || y >= c.H {
		return nil
	}
	var u uvCells
	cell := u.on(c.Tab).toUV(c.Row(y)[x])
	return &cell
}

func (c *frameCanvas) testLines() []uv.Line {
	return cellLines(&c.Buffer)
}

func cellLines(b *kcell.Buffer) []uv.Line {
	var u uvCells
	u.on(b.Tab)
	out := make([]uv.Line, b.H)
	for y := range b.H {
		row := b.Row(y)
		line := make(uv.Line, b.W)
		for x := range row {
			line[x] = u.toUV(row[x])
		}
		out[y] = line
	}
	return out
}

func setTestCell(canvas *frameCanvas, x, y int, c *uv.Cell) {
	var u uvCells
	canvas.Set(x, y, u.on(canvas.Tab).cell(c))
}

func (c *frameCanvas) drawString(s string) {
	c.drawText(c.Bounds(), s)
}

func (c *ckCanvas) cellAt(x, y int) *uv.Cell {
	if x < 0 || y < 0 || x >= c.w || y >= c.h {
		return nil
	}
	var u uvCells
	cell := u.on(c.tab).toUV(c.buf.Row(y)[x])
	return &cell
}
