package input

import (
	"strings"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"tuios.dev/vt"
)

const searchBlock = 256

func narrowedLines(cm *terminal.CopyMode, gen uint64, sbLen int) ([]int, bool) {
	c := &cm.SearchCache
	if !c.Valid || c.Capped ||
		c.HistoryGen != gen || c.HistoryLen != sbLen || c.CaseSensitive != cm.CaseSensitive ||
		c.Query == "" || !strings.HasPrefix(cm.SearchQuery(), c.Query) {
		return nil, false
	}
	var lines []int
	for _i := len(c.Matches) - 1; _i >= 0; _i-- {
		m := c.Matches[_i]
		if m.Line < sbLen && (len(lines) == 0 || lines[len(lines)-1] != m.Line) {
			lines = append(lines, m.Line)
		}
	}
	return lines, true
}

func executeSearch(cm *terminal.CopyMode, grid terminal.CopyGrid, maxSearchMatches int) {
	cm.SearchMatches = nil
	if cm.SearchQuery() == "" {
		restoreSearchOrigin(cm, grid)
		return
	}

	term := grid.Text()
	scrollbackLen := grid.ScrollbackLen()
	screenHeight := term.Height()
	gen := term.ScrollbackGeneration()

	var lines [][]terminal.SearchMatch
	total := 0
	m := vt.NewLineMatcher(cm.SearchQuery(), cm.CaseSensitive)
	width := term.Width()
	rm, hasMatchRow := term.(copyRowMatcher)
	ci, _ := term.(copyCellInto)
	var scratch uv.Cell
	var found []terminal.SearchMatch
	emit := func(line, startCol, endCol int) bool {
		found = append(found, terminal.SearchMatch{Line: line, StartX: startCol, EndX: endCol})
		return true
	}
	var rowY int
	cellAt := func(x int) *uv.Cell {
		return readCopyCell(term, ci, x, rowY, &scratch)
	}
	for y := screenHeight - 1; y >= 0 && total < maxSearchMatches; y-- {
		found = nil
		if hasMatchRow {
			rm.MatchRow(m, scrollbackLen+y, y, emit)
		} else {
			rowY = y
			m.Match(scrollbackLen+y, width, width, cellAt, emit)
		}
		if len(found) > 0 {
			lines = append(lines, found)
			total += len(found)
		}
	}

	rawQuery := cm.SearchQuery()
	only, narrowed := narrowedLines(cm, gen, scrollbackLen)
	var block [][]terminal.SearchMatch
	for end := scrollbackLen; end > 0 && total < maxSearchMatches; {
		if narrowed {
			if len(only) == 0 {
				break
			}
			end = only[0] + 1
		}
		from := max(end-searchBlock, 0)
		var candidates []int
		if narrowed {
			n := 1
			for n < len(only) && only[n] >= from {
				n++
			}
			candidates, only = only[:n], only[n:]
			from = candidates[n-1]
		}
		block = block[:0]
		lastLine := -1
		candPos := len(candidates) - 1
		term.SearchScrollback(from, end, rawQuery, cm.CaseSensitive, func(i, startCol, endCol int) bool {
			if narrowed {
				for candPos >= 0 && candidates[candPos] < i {
					candPos--
				}
				if candPos < 0 || candidates[candPos] != i {
					return true
				}
			}
			m := terminal.SearchMatch{Line: i, StartX: startCol, EndX: endCol}
			if i == lastLine && len(block) > 0 {
				block[len(block)-1] = append(block[len(block)-1], m)
			} else {
				block = append(block, []terminal.SearchMatch{m})
				lastLine = i
			}
			return true
		})
		for k := len(block) - 1; k >= 0 && total < maxSearchMatches; k-- {
			lines = append(lines, block[k])
			total += len(block[k])
		}
		end = from
	}
	cm.SearchMatches = make([]terminal.SearchMatch, 0, total)
	for _i := len(lines) - 1; _i >= 0; _i-- {
		line := lines[_i]
		cm.SearchMatches = append(cm.SearchMatches, line...)
	}

	cm.SearchCache = terminal.SearchCache{
		Query:         cm.SearchQuery(),
		Matches:       cm.SearchMatches,
		CacheTime:     time.Now(),
		Valid:         true,
		CaseSensitive: cm.CaseSensitive,
		Capped:        total >= maxSearchMatches,
		HistoryGen:    gen,
		HistoryLen:    scrollbackLen,
	}

	jumpFromOrigin(cm, grid)
}

func jumpFromOrigin(cm *terminal.CopyMode, grid terminal.CopyGrid) {
	o := cm.SearchOrigin
	idx, _ := searchFrom(cm.SearchMatches, o.Line, o.CursorX, cm.SearchBackward)
	if idx < 0 {
		restoreSearchOrigin(cm, grid)
		return
	}
	cm.CurrentMatch = idx
	jumpToMatch(cm, grid, idx)
}

func restoreSearchOrigin(cm *terminal.CopyMode, grid terminal.CopyGrid) {
	o := cm.SearchOrigin
	sb := grid.ScrollbackLen()
	last := grid.LastContentRow()
	row := min(max(o.Row, 0), last)
	offset := min(max(sb-o.Line+row, 0), sb)
	cm.CursorX = o.CursorX
	cm.CursorY = min(max(o.Line-sb+offset, 0), last)
	cm.ScrollOffset = offset
	grid.SetScrollOffset(offset)
}

func searchFrom(matches []terminal.SearchMatch, absY, x int, backward bool) (idx int, wrapped bool) {
	if len(matches) == 0 {
		return -1, false
	}
	if backward {
		for i := len(matches) - 1; i >= 0; i-- {
			m := matches[i]
			if m.Line < absY || (m.Line == absY && m.StartX < x) {
				return i, false
			}
		}
		return len(matches) - 1, true
	}
	for i, m := range matches {
		if m.Line > absY || (m.Line == absY && m.StartX > x) {
			return i, false
		}
	}
	return 0, true
}

func stepMatch(cm *terminal.CopyMode, grid terminal.CopyGrid, backward bool) (wrapped bool) {
	idx, wrapped := searchFrom(cm.SearchMatches, getAbsoluteY(cm, grid), cm.CursorX, backward)
	if idx < 0 {
		return false
	}
	cm.CurrentMatch = idx
	jumpToMatch(cm, grid, idx)
	return wrapped
}

func jumpToMatch(cm *terminal.CopyMode, grid terminal.CopyGrid, matchIdx int) {
	if matchIdx < 0 || matchIdx >= len(cm.SearchMatches) {
		return
	}

	match := cm.SearchMatches[matchIdx]
	scrollbackLen := grid.ScrollbackLen()

	if cm.SelectionState().InVisual() {
		top := scrollbackLen - cm.ScrollOffset
		if row := match.Line - top; row >= 0 && row < grid.ContentHeight() {
			cm.CursorY = row
			cm.CursorX = match.StartX
			return
		}
	}

	if match.Line < scrollbackLen {
		cm.ScrollOffset = scrollbackLen - match.Line
		grid.SetScrollOffset(cm.ScrollOffset)
		cm.CursorY = 0
	} else {
		screenLine := match.Line - scrollbackLen
		cm.ScrollOffset = 0
		grid.SetScrollOffset(cm.ScrollOffset)
		cm.CursorY = min(screenLine, grid.LastContentRow())
	}

	cm.CursorX = match.StartX
}

func searchPrompt(backward bool) string {
	if backward {
		return "?"
	}
	return "/"
}

func searchWrapMessage(backward bool) string {
	if backward {
		return "Search reached the top. It continues at the bottom."
	}
	return "Search reached the bottom. It continues at the top."
}
