package session

import (
	uv "github.com/charmbracelet/ultraviolet"
	"tuios.dev/shot"
	"tuios.dev/vt"
)

type cellIntoTerminal interface {
	CellInto(x, y int, dst *uv.Cell) bool
}

type mainCellIntoTerminal interface {
	MainCellInto(x, y int, dst *uv.Cell) bool
}

type mainRowTextAppender interface {
	AppendMainRowText(dst []byte, y int) []byte
}

//go:noinline
func readMainCell(t vt.Terminal, mci mainCellIntoTerminal, x, y int, scratch *uv.Cell) *uv.Cell {
	if mci != nil {
		if mci.MainCellInto(x, y, scratch) {
			return scratch
		}
		return nil
	}
	return t.MainCellAt(x, y)
}

func appendMainScreenRow(term vt.Terminal, appender mainRowTextAppender, mci mainCellIntoTerminal, buf []byte, y int) []byte {
	if appender != nil {
		return appender.AppendMainRowText(buf[:0], y)
	}
	buf = buf[:0]
	var scratch uv.Cell
	width := term.Width()
	for x := 0; x < width; x++ {
		cell := readMainCell(term, mci, x, y, &scratch)
		if cell == nil || cell.Content == "" {
			buf = append(buf, ' ')
			continue
		}
		buf = append(buf, cell.Content...)
		if cell.Width > 1 {
			x += cell.Width - 1
		}
	}
	for len(buf) > 0 && buf[len(buf)-1] == ' ' {
		buf = buf[:len(buf)-1]
	}
	return buf
}

func (p *PTY) screenshotGrid(palette *shot.Palette, scrollbackRows int, cursor bool) *shot.Grid {
	p.terminalMu.RLock()
	defer p.terminalMu.RUnlock()
	if p.terminal == nil {
		return nil
	}
	return gridOf(p.terminal, palette, scrollbackRows, cursor)
}

func gridOf(t vt.Terminal, palette *shot.Palette, scrollbackRows int, cursor bool) *shot.Grid {
	if palette == nil {
		palette = shot.XTermPalette()
	}
	cols, rows := t.Width(), t.Height()
	if cols <= 0 || rows <= 0 {
		return nil
	}

	held := t.ScrollbackLen()
	if scrollbackRows < 0 || scrollbackRows > held {
		scrollbackRows = held
	}
	g := shot.NewGrid(cols, rows+scrollbackRows, palette.FG, palette.BG)

	for i := range scrollbackRows {
		line := vt.ClipHistoryRow(t.ScrollbackLine(held-scrollbackRows+i), cols)
		row := g.Cells[i]
		for x := 0; x < cols && x < len(line); x++ {
			cell := line[x]
			row[x] = shot.MakeCell(vt.CellText(cell.Content), cell.Width, cell.Style, cell.Link, palette)
		}
	}

	ci, _ := t.(cellIntoTerminal)
	var scratch uv.Cell
	for y := range rows {
		row := g.Cells[scrollbackRows+y]
		for x := range cols {
			var cell *uv.Cell
			if ci != nil {
				if ci.CellInto(x, y, &scratch) {
					cell = &scratch
				}
			} else {
				cell = t.CellAt(x, y)
			}
			if cell == nil {
				continue
			}
			row[x] = shot.MakeCell(vt.CellText(cell.Content), cell.Width, cell.Style, cell.Link, palette)
		}
	}

	if cursor {
		pos := t.CursorPosition()
		g.ReverseCursor(pos.X, scrollbackRows+pos.Y)
	}
	return g
}
