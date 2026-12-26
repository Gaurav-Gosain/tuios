package input

import (
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	uv "github.com/charmbracelet/ultraviolet"
)

func moveLeft(cm *terminal.CopyMode, grid terminal.CopyGrid) {
	if cm.CursorX > 0 {
		cm.CursorX--
		for cm.CursorX > 0 {
			cell := getCellAtCursor(cm, grid)
			if cell == nil || cell.Width > 0 {
				break
			}
			cm.CursorX--
		}
	}
}

func moveRight(cm *terminal.CopyMode, grid terminal.CopyGrid) {
	maxX := grid.LastContentCol()
	if cm.CursorX < maxX {
		cm.CursorX++
		for cm.CursorX < maxX {
			cell := getCellAtCursor(cm, grid)
			if cell == nil || cell.Width > 0 {
				break
			}
			cm.CursorX++
		}
	}
}

func moveUp(cm *terminal.CopyMode, grid terminal.CopyGrid) {
	midPoint := grid.ViewHeight() / 2

	if cm.CursorY > midPoint {
		cm.CursorY--
	} else if cm.ScrollOffset < grid.ScrollbackLen() {
		cm.ScrollOffset++
		grid.SetScrollOffset(cm.ScrollOffset)
	} else if cm.CursorY > 0 {
		cm.CursorY--
	}
}

func moveDown(cm *terminal.CopyMode, grid terminal.CopyGrid) {
	midPoint := grid.ViewHeight() / 2

	if cm.CursorY < midPoint {
		cm.CursorY++
	} else if cm.ScrollOffset > 0 {
		cm.ScrollOffset--
		grid.SetScrollOffset(cm.ScrollOffset)
	} else if cm.CursorY < grid.LastContentRow() {
		cm.CursorY++
	}
}

func wrapDown(cm *terminal.CopyMode, grid terminal.CopyGrid) bool {
	y, off := cm.CursorY, cm.ScrollOffset
	moveDown(cm, grid)
	if cm.CursorY == y && cm.ScrollOffset == off {
		return false
	}
	cm.CursorX = 0
	return true
}

const wordMotionLimit = 1000

func wordMotion(move func(*terminal.CopyMode, terminal.CopyGrid, bool), big bool) copyMotion {
	return repeated(func(cm *terminal.CopyMode, grid terminal.CopyGrid) {
		move(cm, grid, big)
	})
}

func wordType(cell *uv.Cell, big bool) int {
	if cell == nil || cell.Content == " " || cell.Content == "\t" {
		return 0
	}
	if big {
		return 1
	}
	return getCharType(cell.Content)
}

func advanceWord(cm *terminal.CopyMode, grid terminal.CopyGrid, maxX int) bool {
	if cm.CursorX >= maxX {
		return wrapDown(cm, grid)
	}
	cm.CursorX++
	return true
}

func moveWordForward(cm *terminal.CopyMode, grid terminal.CopyGrid, big bool) {
	maxX := grid.LastContentCol()
	current := wordType(getCellAtCursor(cm, grid), big)
	if current != 0 {
		for range wordMotionLimit {
			if wordType(getCellAtCursor(cm, grid), big) != current || !advanceWord(cm, grid, maxX) {
				break
			}
		}
	}
	for range wordMotionLimit {
		if wordType(getCellAtCursor(cm, grid), big) != 0 || !advanceWord(cm, grid, maxX) {
			break
		}
	}
}

func moveWordBackward(cm *terminal.CopyMode, grid terminal.CopyGrid, big bool) {
	maxX := grid.LastContentCol()
	for range wordMotionLimit + 1 {
		if cm.CursorX > 0 {
			cm.CursorX--
		} else if cm.CursorY > 0 || cm.ScrollOffset > 0 {
			moveUp(cm, grid)
			cm.CursorX = maxX
		} else {
			return
		}
		if wordType(getCellAtCursor(cm, grid), big) != 0 {
			break
		}
	}

	current := wordType(getCellAtCursor(cm, grid), big)
	for range wordMotionLimit {
		if cm.CursorX == 0 {
			break
		}
		prev := wordType(getCellAtCol(cm, grid, cm.CursorX-1), big)
		if big && prev == 0 || !big && prev != current {
			break
		}
		cm.CursorX--
	}
}

func moveWordEnd(cm *terminal.CopyMode, grid terminal.CopyGrid, big bool) {
	maxX := grid.LastContentCol()
	if cm.CursorX >= maxX {
		wrapDown(cm, grid)
		return
	}
	cm.CursorX++
	for range wordMotionLimit {
		if wordType(getCellAtCursor(cm, grid), big) != 0 || !advanceWord(cm, grid, maxX) {
			break
		}
	}
	for range wordMotionLimit {
		if cm.CursorX >= maxX || wordType(getCellAtCol(cm, grid, cm.CursorX+1), big) == 0 {
			break
		}
		cm.CursorX++
	}
}

func moveHalfPageUp(cm *terminal.CopyMode, grid terminal.CopyGrid) {
	lines := max(1, grid.ViewHeight()/2)
	for range lines {
		moveUp(cm, grid)
	}
}

func moveHalfPageDown(cm *terminal.CopyMode, grid terminal.CopyGrid) {
	lines := max(1, grid.ViewHeight()/2)
	for range lines {
		moveDown(cm, grid)
	}
}

func movePageUp(cm *terminal.CopyMode, grid terminal.CopyGrid) {
	lines := max(1, grid.ContentHeight())
	for range lines {
		moveUp(cm, grid)
	}
}

func movePageDown(cm *terminal.CopyMode, grid terminal.CopyGrid) {
	lines := max(1, grid.ContentHeight())
	for range lines {
		moveDown(cm, grid)
	}
}

func moveToTop(cm *terminal.CopyMode, grid terminal.CopyGrid) {
	cm.ScrollOffset = grid.ScrollbackLen()
	grid.SetScrollOffset(cm.ScrollOffset)
	cm.CursorY = 0
	cm.CursorX = 0
}

func moveToBottom(cm *terminal.CopyMode, grid terminal.CopyGrid) {
	cm.ScrollOffset = 0
	grid.SetScrollOffset(cm.ScrollOffset)
	cm.CursorY = grid.LastContentRow()
	cm.CursorX = 0
}

func moveParagraphUp(cm *terminal.CopyMode, grid terminal.CopyGrid) {
	maxIterations := 1000
	foundNonBlank := false

	for range maxIterations {
		absY := getAbsoluteY(cm, grid)
		lineText := getLineText(cm, grid, absY)
		isBlank := len([]rune(lineText)) == 0 || isBlankLine(lineText)

		if foundNonBlank && isBlank {
			break
		}
		if !isBlank {
			foundNonBlank = true
		}

		if cm.CursorY > 0 {
			cm.CursorY--
		} else if cm.ScrollOffset < grid.ScrollbackLen() {
			cm.ScrollOffset++
			grid.SetScrollOffset(cm.ScrollOffset)
		} else {
			break
		}
	}

	for range maxIterations {
		absY := getAbsoluteY(cm, grid)
		lineText := getLineText(cm, grid, absY)
		if !isBlankLine(lineText) {
			break
		}

		if cm.CursorY > 0 {
			cm.CursorY--
		} else if cm.ScrollOffset < grid.ScrollbackLen() {
			cm.ScrollOffset++
			grid.SetScrollOffset(cm.ScrollOffset)
		} else {
			break
		}
	}
}

func moveParagraphDown(cm *terminal.CopyMode, grid terminal.CopyGrid) {
	maxIterations := 1000
	foundNonBlank := false

	for range maxIterations {
		absY := getAbsoluteY(cm, grid)
		lineText := getLineText(cm, grid, absY)
		isBlank := len([]rune(lineText)) == 0 || isBlankLine(lineText)

		if foundNonBlank && isBlank {
			break
		}
		if !isBlank {
			foundNonBlank = true
		}

		if cm.CursorY < grid.LastContentRow() {
			cm.CursorY++
		} else if cm.ScrollOffset > 0 {
			cm.ScrollOffset--
			grid.SetScrollOffset(cm.ScrollOffset)
		} else {
			break
		}
	}

	for range maxIterations {
		absY := getAbsoluteY(cm, grid)
		lineText := getLineText(cm, grid, absY)
		if !isBlankLine(lineText) {
			break
		}

		if cm.CursorY < grid.LastContentRow() {
			cm.CursorY++
		} else if cm.ScrollOffset > 0 {
			cm.ScrollOffset--
			grid.SetScrollOffset(cm.ScrollOffset)
		} else {
			break
		}
	}
}

func moveToMatchingBracket(cm *terminal.CopyMode, grid terminal.CopyGrid) {
	cell := getCellAtCursor(cm, grid)
	if cell == nil || cell.Content == "" {
		return
	}

	char := cell.Content
	var matchChar string
	var direction int

	switch char {
	case "(":
		matchChar = ")"
		direction = 1
	case ")":
		matchChar = "("
		direction = -1
	case "[":
		matchChar = "]"
		direction = 1
	case "]":
		matchChar = "["
		direction = -1
	case "{":
		matchChar = "}"
		direction = 1
	case "}":
		matchChar = "{"
		direction = -1
	case "<":
		matchChar = ">"
		direction = 1
	case ">":
		matchChar = "<"
		direction = -1
	default:
		return
	}

	depth := 1
	maxIterations := 10000

	for i := 0; i < maxIterations && depth > 0; i++ {
		if direction > 0 {
			if cm.CursorX < grid.LastContentCol() {
				cm.CursorX++
			} else {
				cm.CursorX = 0
				if cm.CursorY < grid.LastContentRow() {
					cm.CursorY++
				} else if cm.ScrollOffset > 0 {
					cm.ScrollOffset--
					grid.SetScrollOffset(cm.ScrollOffset)
				} else {
					break
				}
			}
		} else {
			if cm.CursorX > 0 {
				cm.CursorX--
			} else {
				cm.CursorX = grid.LastContentCol()
				if cm.CursorY > 0 {
					cm.CursorY--
				} else if cm.ScrollOffset < grid.ScrollbackLen() {
					cm.ScrollOffset++
					grid.SetScrollOffset(cm.ScrollOffset)
				} else {
					break
				}
			}
		}

		currentCell := getCellAtCursor(cm, grid)
		if currentCell != nil && currentCell.Content != "" {
			currentChar := currentCell.Content
			switch currentChar {
			case char:
				depth++
			case matchChar:
				depth--
			}
		}
	}
}
