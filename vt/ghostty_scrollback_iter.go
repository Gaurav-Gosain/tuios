//go:build ghostty

package vt

import (
	"strings"

	uv "github.com/charmbracelet/ultraviolet"
	gh "go.mitchellh.com/libghostty"
)

func (t *GhosttyTerminal) historySourceLocked() *gh.Terminal {
	if t.closed.Load() {
		return nil
	}
	if t.activeAltLiveLocked() {
		return t.altHistoryLocked()
	}
	return t.term
}

func (t *GhosttyTerminal) historyRangeLocked(from, end int) (*gh.Terminal, int, int) {
	from, end = max(from, 0), min(end, t.scrollbackLenLocked())
	if from >= end {
		return nil, from, end
	}
	return t.historySourceLocked(), from, end
}

// ScrollbackRows implements Terminal.ScrollbackRows. fn runs under the
// terminal's lock.
func (t *GhosttyTerminal) ScrollbackRows(from, end int, fn func(index int, line uv.Line) bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.flushRestoreLocked()
	src, from, end := t.historyRangeLocked(from, end)
	if src == nil {
		return
	}
	for i := from; i < end; i++ {
		if !fn(i, t.readHistoryLineLocked(src, i)) {
			return
		}
	}
}

// ScrollbackText implements Terminal.ScrollbackText. fn runs under the
// terminal's lock.
func (t *GhosttyTerminal) ScrollbackText(from, end int, fn func(index, width int, cells []TextCell) bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.flushRestoreLocked()
	src, from, end := t.historyRangeLocked(from, end)
	if src == nil {
		return
	}
	var cells []TextCell
	var text []byte
	var ends []int
	t.eachHistoryText(src, from, end, t.width, func(i int, line uv.Line) bool {
		text, ends = text[:0], ends[:0]
		for x := range line {
			text = append(text, line[x].Content...)
			ends = append(ends, len(text))
		}
		cells = cells[:0]
		at := 0
		for x := range line {
			cells = append(cells, TextCell{Content: text[at:ends[x]:ends[x]], Width: line[x].Width})
			at = ends[x]
		}
		return fn(i, len(line), cells)
	})
}

// SearchScrollback implements Terminal.SearchScrollback.
func (t *GhosttyTerminal) SearchScrollback(from, end int, query string, caseSensitive bool, fn func(line, startCol, endCol int) bool) {
	if query == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.flushRestoreLocked()
	src, from, end := t.historyRangeLocked(from, end)
	if src == nil {
		return
	}
	m := newLineMatcher(query, !caseSensitive)
	plain := caseSensitive && !m.pad && asciiRunLen(m.query) == len(m.query)
	for lo := from; lo < end; lo += historyReadBlock {
		hi := min(lo+historyReadBlock, end)
		if plain {
			text, ok := formatHistoryVT(src, lo+t.historyStart, hi+t.historyStart, t.width)
			if ok && plainHistoryBlock(text, hi-lo, t.width) {
				if !searchPlainHistory(text, lo, query, fn) {
					return
				}
				continue
			}
		}
		more := true
		t.eachHistoryText(src, lo, hi, t.width, func(i int, line uv.Line) bool {
			more = m.Match(i, len(line), len(line), func(x int) *uv.Cell { return &line[x] }, fn)
			return more
		})
		if !more {
			return
		}
	}
}

func plainHistoryBlock(text string, rows, width int) bool {
	for i := range rows {
		row, rest, sep := strings.Cut(text, "\r\n")
		if sep != (i+1 < rows) || len(row) > width || asciiRunLen([]byte(row)) != len(row) {
			return false
		}
		text = rest
	}
	return true
}

func searchPlainHistory(text string, line int, query string, fn func(int, int, int) bool) bool {
	for row := range strings.SplitSeq(text, "\r\n") {
		for col := 0; ; {
			at := strings.Index(row[col:], query)
			if at < 0 {
				break
			}
			start := col + at
			col = start + len(query)
			if !fn(line, start, col) {
				return false
			}
		}
		line++
	}
	return true
}

// AppendScrollbackSelection implements Terminal.AppendScrollbackSelection.
func (t *GhosttyTerminal) AppendScrollbackSelection(buf *strings.Builder, fromLine, fromCol, endLine, endCol int) {
	if fromLine > endLine {
		return
	}
	n := t.ScrollbackLen()
	fromLine = max(fromLine, 0)
	endLine = min(endLine, n-1)
	if fromLine > endLine {
		return
	}
	t.ScrollbackRows(fromLine, endLine+1, func(i int, line uv.Line) bool {
		wrapped, known := t.scrollbackSoftWrappedLocked(i)
		wraps := i < endLine && known && wrapped
		lo, hi := 0, -1
		if i == fromLine {
			lo = fromCol
		}
		if i == endLine {
			hi = endCol
		}
		WriteSelectedLine(buf, line, lo, hi, wraps, wraps && t.scrollbackPaddedLocked(i))
		return true
	})
}

// CopyScrollback implements Terminal.CopyScrollback. The library has no copy
// of its lines that is cheap to take, and reading them one cell at a time
// cost about 50 ms and 40 MB for 1000 rows of 200 columns, all under the
// lock. So under the lock the library writes a snapshot of the terminal, a
// few hundred bytes a row, and the palette is copied. The lines are read out
// of the decoded snapshot on first use of the copy, after the caller let go
// of the lock.
func (t *GhosttyTerminal) CopyScrollback(from, end int) *ScrollbackCopy {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.flushRestoreLocked()
	if t.closed.Load() {
		return &ScrollbackCopy{}
	}
	from, end = max(from, 0), min(end, t.scrollbackLenLocked())
	if from >= end {
		return &ScrollbackCopy{}
	}
	data, err := t.term.Snapshot()
	if err != nil || len(data) == 0 {
		return t.copyScrollbackLocked(from, end)
	}
	alt := t.activeAltLiveLocked()
	from, end = from+t.historyStart, end+t.historyStart
	width, pal := t.width, t.paletteLocked()
	return lazyScrollbackCopy(func() *Scrollback {
		src := decodeHistorySnapshot(data, alt)
		if src == nil {
			return nil
		}
		defer src.Close()
		c := &ScrollbackCopy{}
		for i := from; i < end; i++ {
			c.push(t.readHistoryLine(src, i, width, pal),
				ghosttyRowFlags(src, i, width), end-from)
		}
		return c.sb
	})
}

func (t *GhosttyTerminal) copyScrollbackLocked(from, end int) *ScrollbackCopy {
	src := t.historySourceLocked()
	if src == nil {
		return &ScrollbackCopy{}
	}
	c := &ScrollbackCopy{}
	for i := from; i < end; i++ {
		c.push(t.readHistoryLineLocked(src, i),
			ghosttyRowFlags(src, t.historyStart+i, t.width), end-from)
	}
	return c
}

func ghosttyRowFlags(src *gh.Terminal, y, width int) rowFlag {
	if !ghosttyRowWrap(src, gh.Point{Tag: gh.PointTagHistory, Y: uint32(y)}) {
		return 0
	}
	if ghosttySpacerHead(src, gh.Point{Tag: gh.PointTagHistory, X: uint16(max(width-1, 0)), Y: uint32(y)}) {
		return rowWrapped | rowPadded
	}
	return rowWrapped
}

func decodeHistorySnapshot(data []byte, alt bool) *gh.Terminal {
	dec, err := gh.NewSnapshotDecoderBytes(data)
	if err != nil {
		return nil
	}
	defer dec.Close()
	src, err := dec.Decode()
	if err != nil || src == nil {
		return nil
	}
	if alt {
		src.VTWrite([]byte("\x1b[?1049l\x1b[?1047l"))
	}
	return src
}

// ScrollbackBase implements [Terminal.ScrollbackBase].
func (t *GhosttyTerminal) ScrollbackBase() (int64, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.historyBase, !t.closed.Load()
}

// ScrollbackEpoch implements [Terminal.ScrollbackEpoch].
func (t *GhosttyTerminal) ScrollbackEpoch() uint64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.historyEpoch
}

// SetScrollbackBase implements [Terminal.SetScrollbackBase].
func (t *GhosttyTerminal) SetScrollbackBase(base int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.renumberLocked(base)
}

func (t *GhosttyTerminal) renumberLocked(base int64) {
	if t.historyBase != base {
		t.historyBase = base
		t.historyEpoch++
		t.scrollGeneration++
	}
}

// ScrollbackGeneration is a number that changes whenever the history may
// have. The library does not say when its history changes, so this is the
// count of writes, which changes more often than it has to.
func (t *GhosttyTerminal) ScrollbackGeneration() uint64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.scrollGeneration
}

// HistoryDropped returns the cumulative trim count for pane streams.
// Unlike ScrollbackBase, this count never rebases on snapshot restore.
func (t *GhosttyTerminal) HistoryDropped() int64 {
	return t.semanticMarkers.trimmed.Load()
}
