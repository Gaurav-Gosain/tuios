package input

import (
	"strings"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"tuios.dev/vt"
)

const searchBlock = 256

type reverseSearchText interface {
	SearchScrollbackReverse(from, end int, query string, caseSensitive bool, only []int, fn func(line, startCol, endCol int) bool) bool
}

func narrowedLines(cm *terminal.CopyMode, gen uint64, sbLen int) (lines []int, minLine int, ok bool) {
	c := &cm.SearchCache
	if !c.Valid ||
		c.HistoryGen != gen || c.HistoryLen != sbLen || c.CaseSensitive != cm.CaseSensitive ||
		c.Query == "" || !strings.HasPrefix(cm.SearchQuery(), c.Query) {
		return nil, 0, false
	}
	for i := len(c.Matches) - 1; i >= 0; i-- {
		m := c.Matches[i]
		if m.Line < sbLen && (len(lines) == 0 || lines[len(lines)-1] != m.Line) {
			lines = append(lines, m.Line)
		}
	}
	if c.Capped {
		return lines, c.MinLine, true
	}
	return lines, 0, true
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

	var rev []terminal.SearchMatch
	total := 0
	m := vt.NewLineMatcher(cm.SearchQuery(), cm.CaseSensitive)
	width := term.Width()
	rm, hasMatchRow := term.(copyRowMatcher)
	ci, _ := term.(copyCellInto)
	var scratch uv.Cell
	emitScreen := func(line, startCol, endCol int) bool {
		rev = append(rev, terminal.SearchMatch{Line: line, StartX: startCol, EndX: endCol})
		total++
		return true
	}
	var rowY int
	cellAt := func(x int) *uv.Cell {
		return readCopyCell(term, ci, x, rowY, &scratch)
	}
	for y := screenHeight - 1; y >= 0 && total < maxSearchMatches; y-- {
		if hasMatchRow {
			rm.MatchRow(m, scrollbackLen+y, y, emitScreen)
		} else {
			rowY = y
			m.Match(scrollbackLen+y, width, width, cellAt, emitScreen)
		}
	}

	rawQuery := cm.SearchQuery()
	screenMatches := len(rev)
	only, prevMinLine, narrowed := narrowedLines(cm, gen, scrollbackLen)
	minLine := 0
	if total >= maxSearchMatches {
		minLine = scrollbackLen
	}

	usedReverse := false
	if total < maxSearchMatches && scrollbackLen > 0 {
		if rst, ok := term.(reverseSearchText); ok {
			lastLine := -1
			cappedStop := false
			emitRev := func(line, startCol, endCol int) bool {
				if line != lastLine && total >= maxSearchMatches {
					cappedStop = true
					return false
				}
				rev = append(rev, terminal.SearchMatch{Line: line, StartX: startCol, EndX: endCol})
				lastLine = line
				total++
				return true
			}
			if narrowed {
				if len(only) > 0 {
					usedReverse = rst.SearchScrollbackReverse(0, scrollbackLen, rawQuery, cm.CaseSensitive, only, emitRev)
				} else {
					usedReverse = rst.SearchScrollbackReverse(0, 0, rawQuery, cm.CaseSensitive, nil, emitRev)
				}
				if usedReverse && !cappedStop && total < maxSearchMatches && prevMinLine > 0 {
					usedReverse = rst.SearchScrollbackReverse(0, prevMinLine, rawQuery, cm.CaseSensitive, nil, emitRev)
				}
			} else {
				usedReverse = rst.SearchScrollbackReverse(0, scrollbackLen, rawQuery, cm.CaseSensitive, nil, emitRev)
			}
			if usedReverse && (cappedStop || total >= maxSearchMatches) {
				if lastLine >= 0 {
					minLine = lastLine
				} else {
					minLine = scrollbackLen
				}
			} else if !usedReverse {
				rev = rev[:screenMatches]
				total = screenMatches
			}
		}
	}

	if !usedReverse && total < maxSearchMatches {
		narrowedUncapped := narrowed && !cm.SearchCache.Capped
		var block []terminal.SearchMatch
		for end := scrollbackLen; end > 0 && total < maxSearchMatches; {
			if narrowedUncapped {
				if len(only) == 0 {
					break
				}
				end = only[0] + 1
			}
			from := max(end-searchBlock, 0)
			var candidates []int
			if narrowedUncapped {
				n := 1
				for n < len(only) && only[n] >= from {
					n++
				}
				candidates, only = only[:n], only[n:]
				from = candidates[n-1]
			}
			block = block[:0]
			candPos := len(candidates) - 1
			term.SearchScrollback(from, end, rawQuery, cm.CaseSensitive, func(i, startCol, endCol int) bool {
				if narrowedUncapped {
					for candPos >= 0 && candidates[candPos] < i {
						candPos--
					}
					if candPos < 0 || candidates[candPos] != i {
						return true
					}
				}
				block = append(block, terminal.SearchMatch{Line: i, StartX: startCol, EndX: endCol})
				return true
			})
			for k := len(block); k > 0 && total < maxSearchMatches; {
				line := block[k-1].Line
				start := k - 1
				for start > 0 && block[start-1].Line == line {
					start--
				}
				rev = append(rev, block[start:k]...)
				total += k - start
				minLine = line
				k = start
			}
			end = from
		}
		if total < maxSearchMatches {
			minLine = 0
		}
	}

	cm.SearchMatches = make([]terminal.SearchMatch, 0, len(rev))
	for k := len(rev); k > 0; {
		line := rev[k-1].Line
		start := k - 1
		for start > 0 && rev[start-1].Line == line {
			start--
		}
		cm.SearchMatches = append(cm.SearchMatches, rev[start:k]...)
		k = start
	}

	cm.SearchCache = terminal.SearchCache{
		Query:         cm.SearchQuery(),
		Matches:       cm.SearchMatches,
		CacheTime:     time.Now(),
		Valid:         true,
		CaseSensitive: cm.CaseSensitive,
		Capped:        total >= maxSearchMatches,
		MinLine:       minLine,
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
