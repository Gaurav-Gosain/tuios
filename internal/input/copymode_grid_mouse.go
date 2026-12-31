package input

import (
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

func gridPoint(cm *terminal.CopyMode, grid terminal.CopyGrid, x, y, rows int) int {
	dir := 0
	off := cm.ScrollOffset
	switch {
	case rows <= 0:
		return 0
	case y < 0:
		dir, off, y = -1, min(off+1, grid.ScrollbackLen()), 0
	case y >= rows:
		dir, off, y = 1, max(off-1, 0), rows-1
	}
	if off != cm.ScrollOffset {
		cm.ScrollOffset = off
		grid.SetScrollOffset(off)
	}
	cm.CursorY = y
	cm.CursorX = min(max(x, 0), grid.LastContentCol())
	for cm.CursorX > 0 {
		cell := getCellAtCursor(cm, grid)
		if cell == nil || cell.Width > 0 {
			break
		}
		cm.CursorX--
	}
	return dir
}

func gridPress(cm *terminal.CopyMode, grid terminal.CopyGrid, x, y, rows, clicks int, s *config.Settings) {
	if cm.State.InVisual() {
		cm.State = terminal.CopyModeNormal
	}
	gridPoint(cm, grid, x, y, rows)
	switch clicks {
	case 2:
		gridSelectWord(cm, grid, s)
	case 3:
		enterVisualLine(cm, grid)
	}
}

func gridDrag(cm *terminal.CopyMode, grid terminal.CopyGrid, x, y, rows int) int {
	if !cm.State.InVisual() {
		enterVisualChar(cm, grid)
	}
	dir := gridPoint(cm, grid, x, y, rows)
	updateVisualEnd(cm, grid)
	return dir
}

func gridSelectWord(cm *terminal.CopyMode, grid terminal.CopyGrid, s *config.Settings) {
	if grid.Text() == nil {
		return
	}
	y, x := getAbsoluteY(cm, grid), cm.CursorX
	row := selectionRowCells(grid, y)
	if x < 0 || x >= len(row) || !isSelectionWordChar(row[x], s) {
		return
	}
	start, end := terminal.Position{X: x, Y: y}, terminal.Position{X: x, Y: y}
	for left := row; ; {
		col := start.X - 1
		if col < 0 {
			if start.Y == 0 || !selectionRowWraps(grid, start.Y-1) {
				break
			}
			left = selectionRowCells(grid, start.Y-1)
			col = len(left) - 1
			if selectionRowPadded(grid, start.Y-1) {
				col--
			}
		}
		if col > 0 && left[col].Width == 0 && left[col-1].Width > 1 {
			col--
		}
		if col < 0 || !isSelectionWordChar(left[col], s) {
			break
		}
		if start.X == 0 {
			start.Y--
		}
		start.X = col
	}
	last := grid.ScrollbackLen() + grid.Text().Height() - 1
	for {
		col := end.X + max(1, row[end.X].Width)
		if col >= len(row) || col == len(row)-1 && selectionRowPadded(grid, end.Y) {
			if end.Y >= last || !selectionRowWraps(grid, end.Y) {
				break
			}
			row = selectionRowCells(grid, end.Y+1)
			col = 0
		}
		if col >= len(row) || !isSelectionWordChar(row[col], s) {
			break
		}
		if col == 0 {
			end.Y++
		}
		end.X = col
	}
	cm.State = terminal.CopyModeVisualChar
	cm.VisualStart, cm.VisualEnd = start, end
	cm.CursorX = end.X
	showAbsoluteRow(cm, grid, end.Y)
}
