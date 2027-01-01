package input

import (
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	uv "github.com/charmbracelet/ultraviolet"
	"tuios.dev/vt"
)

func enterVisualChar(cm *terminal.CopyMode, grid terminal.CopyGrid) {
	cm.State = terminal.CopyModeVisualChar
	cm.VisualStart = visualCharPosition(cm, grid, getAbsoluteY(cm, grid))
	cm.VisualEnd = cm.VisualStart
}

func visualCharPosition(cm *terminal.CopyMode, grid terminal.CopyGrid, absY int) terminal.Position {
	p := terminal.Position{X: cm.CursorX, Y: absY}
	if p.X <= 0 || grid.Text() == nil {
		return p
	}
	if w, ok := grid.(*terminal.Window); ok && cm.CursorY < cm.ScrollOffset {
		w.ScrollbackRows(absY, absY+1, func(_ int, line uv.Line) bool {
			if p.X <= len(line) && line[p.X-1].Width > 1 {
				p.X--
			}
			return false
		})
	} else if prev := getCellAtCol(cm, grid, p.X-1); prev != nil && prev.Width > 1 {
		p.X--
	}
	return p
}

func enterVisualLine(cm *terminal.CopyMode, grid terminal.CopyGrid) {
	cm.State = terminal.CopyModeVisualLine
	cm.VisualStart = terminal.Position{Y: getAbsoluteY(cm, grid)}
	updateVisualEnd(cm, grid)
}

func enterVisualBlock(cm *terminal.CopyMode, grid terminal.CopyGrid) {
	cm.State = terminal.CopyModeVisualBlock
	cm.VisualStart = terminal.Position{X: cm.CursorX, Y: getAbsoluteY(cm, grid)}
	cm.VisualEnd = cm.VisualStart
}

func updateVisualEnd(cm *terminal.CopyMode, grid terminal.CopyGrid) {
	absY := getAbsoluteY(cm, grid)

	switch cm.SelectionState() {
	case terminal.CopyModeVisualChar:
		cm.VisualEnd = visualCharPosition(cm, grid, absY)
	case terminal.CopyModeVisualBlock:
		cm.VisualEnd = terminal.Position{X: cm.CursorX, Y: absY}
	case terminal.CopyModeVisualLine:
		first, last := min(cm.VisualStart.Y, absY), max(cm.VisualStart.Y, absY)
		for first > 0 && selectionRowWraps(grid, first-1) {
			first--
		}
		if text := grid.Text(); text != nil {
			bottom := grid.ScrollbackLen() + text.Height() - 1
			for last < bottom && selectionRowWraps(grid, last) {
				last++
			}
		}
		_, endX := getLineContentBounds(cm, grid, last)
		backward := absY < cm.VisualStart.Y
		cm.VisualStart = terminal.Position{Y: first}
		cm.VisualEnd = terminal.Position{X: endX, Y: last}
		if backward {
			cm.VisualStart, cm.VisualEnd = cm.VisualEnd, cm.VisualStart
		}
	}
}

type selectionShape struct {
	block, line bool
	start, end  terminal.Position
}

func shapeOfSelection(cm *terminal.CopyMode) selectionShape {
	if cm.State == terminal.CopyModeVisualBlock {
		topLeft, bottomRight := terminal.BlockCorners(cm.VisualStart, cm.VisualEnd)
		return selectionShape{block: true, start: topLeft, end: bottomRight}
	}
	start, end := cm.VisualStart, cm.VisualEnd
	if start.Y > end.Y || (start.Y == end.Y && start.X > end.X) {
		start, end = end, start
	}
	return selectionShape{line: cm.State == terminal.CopyModeVisualLine, start: start, end: end}
}

func (s selectionShape) writeRows(text *strings.Builder, grid terminal.CopyGrid, from int) {
	if !s.block && grid.Text() != nil {
		sbLen := grid.ScrollbackLen()
		bulkEnd := min(s.end.Y, sbLen-1)
		for bulkEnd >= from && bulkEnd < s.end.Y && selectionRowWraps(grid, bulkEnd) {
			bulkEnd--
		}
		if from <= bulkEnd {
			fromCol := 0
			if !s.line && from == s.start.Y {
				fromCol = s.start.X
			}
			endCol := -1
			if !s.line && bulkEnd == s.end.Y {
				endCol = s.end.X
			}
			grid.Text().AppendScrollbackSelection(text, from, fromCol, bulkEnd, endCol)
			from = bulkEnd + 1
		}
	}
	var rowBuf []uv.Cell
	for y := from; y <= s.end.Y; y++ {
		wraps := !s.block && y < s.end.Y && selectionRowWraps(grid, y)
		var cells []uv.Cell
		cells, rowBuf = selectionRowCellsInto(grid, y, rowBuf)
		s.writeRow(text, y, cells, wraps, wraps && selectionRowPadded(grid, y))
	}
}

func (s selectionShape) writeRow(text *strings.Builder, y int, cells []uv.Cell, wraps, padded bool) {
	if s.block {
		lo, hi := terminal.BlockRowSpan(s.start.X, s.end.X, func(x int) *uv.Cell {
			if x < 0 || x >= len(cells) {
				return nil
			}
			return &cells[x]
		})
		vt.WriteSelectedCells(text, cells, lo, min(hi, lastPrintedCell(cells)))
		if y < s.end.Y {
			text.WriteByte('\n')
		}
		return
	}
	wraps = wraps && y < s.end.Y
	if wraps && padded && len(cells) > 0 {
		cells = cells[:len(cells)-1]
	}
	lo, hi := 0, len(cells)-1
	if !s.line && y == s.start.Y {
		lo = s.start.X
	}
	if !s.line && y == s.end.Y {
		hi = min(hi, s.end.X)
	}
	if !wraps {
		hi = min(hi, lastPrintedCell(cells))
	}
	vt.WriteSelectedCells(text, cells, lo, hi)
	if y < s.end.Y && !wraps {
		text.WriteByte('\n')
	}
}

func extractVisualText(cm *terminal.CopyMode, grid terminal.CopyGrid) string {
	s := shapeOfSelection(cm)
	var text strings.Builder
	s.writeRows(&text, grid, s.start.Y)
	return strings.TrimRight(text.String(), "\n")
}

func selectionRowCells(grid terminal.CopyGrid, y int) []uv.Cell {
	cells, _ := selectionRowCellsInto(grid, y, nil)
	return cells
}

func selectionRowCellsInto(grid terminal.CopyGrid, y int, buf []uv.Cell) ([]uv.Cell, []uv.Cell) {
	scrollbackLen := grid.ScrollbackLen()
	if y < scrollbackLen {
		return grid.ScrollbackLine(y), buf
	}
	screenY := y - scrollbackLen
	term := grid.Text()
	width := term.Width()
	if cap(buf) < width {
		buf = make([]uv.Cell, width)
	}
	cells := buf[:width]
	ci, _ := term.(copyCellInto)
	var scratch uv.Cell
	for x := range cells {
		if cell := readCopyCell(term, ci, x, screenY, &scratch); cell != nil {
			cells[x] = *cell
		} else {
			cells[x] = uv.EmptyCell
		}
	}
	return cells, buf
}

func selectionRowWraps(grid terminal.CopyGrid, y int) bool {
	if grid.Text() == nil {
		return false
	}
	var wrapped, known bool
	if scrollbackLen := grid.ScrollbackLen(); y < scrollbackLen {
		wrapped, known = grid.Text().ScrollbackSoftWrapped(y)
	} else {
		wrapped, known = grid.Text().RowSoftWrapped(y - scrollbackLen)
	}
	return known && wrapped
}

func selectionRowPadded(grid terminal.CopyGrid, y int) bool {
	if grid.Text() == nil {
		return false
	}
	if scrollbackLen := grid.ScrollbackLen(); y < scrollbackLen {
		return grid.Text().ScrollbackPadded(y)
	}
	return grid.Text().RowPadded(y - grid.ScrollbackLen())
}

func lastPrintedCell(cells []uv.Cell) int {
	for x := len(cells) - 1; x >= 0; x-- {
		if c := cells[x].Content; c != "" && c != " " {
			return x
		}
	}
	return -1
}

func getLineContentBounds(_ *terminal.CopyMode, grid terminal.CopyGrid, absY int) (int, int) {
	scrollbackLen := grid.ScrollbackLen()

	var cells []uv.Cell
	if absY < scrollbackLen {
		cells = grid.ScrollbackLine(absY)
	} else {
		screenY := absY - scrollbackLen
		cells = getScreenLineCells(grid.Text(), screenY)
	}

	if len(cells) == 0 {
		return 0, grid.LastContentCol()
	}

	startX := 0
	for i, cell := range cells {
		if cell.Width > 0 && cell.Content != "" && cell.Content != " " {
			startX = i
			break
		}
	}

	endX := len(cells) - 1
	for i := len(cells) - 1; i >= 0; i-- {
		if cells[i].Width > 0 && cells[i].Content != "" && cells[i].Content != " " {
			endX = i
			break
		}
	}

	if endX < startX {
		return 0, 0
	}

	return startX, endX
}

func getLineText(_ *terminal.CopyMode, grid terminal.CopyGrid, absY int) string {
	scrollbackLen := grid.ScrollbackLen()

	if absY < scrollbackLen {
		line := grid.ScrollbackLine(absY)
		if line != nil {
			return extractLineTextFromCells(line)
		}
	} else {
		screenY := absY - scrollbackLen
		return extractScreenLineText(grid.Text(), screenY)
	}

	return ""
}

func swapVisualEnds(cm *terminal.CopyMode, grid terminal.CopyGrid) {
	cm.VisualStart, cm.VisualEnd = cm.VisualEnd, cm.VisualStart
	if cm.State == terminal.CopyModeVisualChar || cm.State == terminal.CopyModeVisualBlock {
		cm.CursorX = cm.VisualEnd.X
	}
	showAbsoluteRow(cm, grid, cm.VisualEnd.Y)
	updateVisualEnd(cm, grid)
}

func showAbsoluteRow(cm *terminal.CopyMode, grid terminal.CopyGrid, absY int) {
	scrollbackLen := grid.ScrollbackLen()
	top := scrollbackLen - cm.ScrollOffset
	switch {
	case absY < top:
		top = absY
	case absY >= top+grid.ContentHeight():
		top = absY - grid.ContentHeight() + 1
	}
	cm.ScrollOffset = max(scrollbackLen-top, 0)
	grid.SetScrollOffset(cm.ScrollOffset)
	cm.CursorY = absY - (scrollbackLen - cm.ScrollOffset)
}
