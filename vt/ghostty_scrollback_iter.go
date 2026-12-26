//go:build ghostty

package vt

import (
	"bytes"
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
	fold := !caseSensitive
	q := query
	if fold {
		q = FoldSearch(q)
	}
	qBytes := []byte(q)
	padSpaces := strings.ContainsRune(q, ' ')
	t.ScrollbackText(from, end, func(i, width int, cells []TextCell) bool {
		var text []byte
		var cellOfByte []int32
		var cols []int32
		add := func(content []byte, cw, col int) {
			if cw == 0 {
				return
			}
			k := int32(len(cols))
			cols = append(cols, int32(col))
			if len(content) == 0 || isSixelMarkerBytes(content) {
				text = append(text, ' ')
				cellOfByte = append(cellOfByte, k)
				return
			}
			before := len(text)
			if fold {
				text = AppendSearchFold(text, content)
			} else {
				text = append(text, content...)
			}
			for range len(text) - before {
				cellOfByte = append(cellOfByte, k)
			}
		}
		for col, tc := range cells {
			add(tc.Content, tc.Width, col)
		}
		nextCol := len(cells)
		if padSpaces {
			for ; nextCol < width; nextCol++ {
				add(spaceByteSlice, 1, nextCol)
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
				return false
			}
			at = stop
		}
		return true
	})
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
		if wraps && t.scrollbackPaddedLocked(i) && len(line) > 0 {
			line = line[:len(line)-1]
		}
		lo := 0
		if i == fromLine {
			lo = max(fromCol, 0)
		}
		hi := len(line) - 1
		if i == endLine && endCol >= 0 && endCol < hi {
			hi = endCol
		}
		if !wraps {
			last := len(line) - 1
			for last >= 0 && (line[last].Content == "" || line[last].Content == " ") {
				last--
			}
			if hi > last {
				hi = last
			}
		}
		for lo > 0 && lo <= hi && line[lo].Width == 0 && line[lo].Content == "" && line[lo-1].Width > 1 {
			lo--
		}
		covered := 0
		for x := lo; x <= hi; x++ {
			c := line[x]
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
				wrapFlag(ghosttyRowWrap(src, gh.Point{Tag: gh.PointTagHistory, Y: uint32(i)})), end-from)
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
			wrapFlag(ghosttyRowWrap(src, gh.Point{Tag: gh.PointTagHistory, Y: uint32(t.historyStart + i)})), end-from)
	}
	return c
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

// ScrollbackBase implements [Terminal.ScrollbackBase]. libghostty-vt does
// not report the lines its page list drops, so the history has no numbers.
func (t *GhosttyTerminal) ScrollbackBase() (int64, bool) { return 0, false }

// ScrollbackEpoch implements [Terminal.ScrollbackEpoch]. See
// ScrollbackBase.
func (t *GhosttyTerminal) ScrollbackEpoch() uint64 { return 0 }

// SetScrollbackBase implements [Terminal.SetScrollbackBase]. See
// ScrollbackBase.
func (t *GhosttyTerminal) SetScrollbackBase(int64) {}

// ScrollbackGeneration is a number that changes whenever the history may
// have. The library does not say when its history changes, so this is the
// count of writes, which changes more often than it has to.
func (t *GhosttyTerminal) ScrollbackGeneration() uint64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.scrollGeneration
}
