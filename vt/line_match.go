package vt

import (
	"bytes"
	"strings"
	"unicode/utf8"
	"unsafe"

	uv "github.com/charmbracelet/ultraviolet"
)

var spaceByteSlice = []byte{' '}

// LineMatcher finds a text in lines of cells as [Terminal.SearchScrollback]
// finds it, for a host that holds lines the emulator does not. It keeps its
// buffers from line to line, so one matcher serves a whole search.
type LineMatcher struct {
	query          []byte
	fold           bool
	pad            bool
	literalMarkers bool
	text           []byte
	cellOfByte     []int32
	cols           []int32
}

// NewLineMatcher returns a matcher for query.
func NewLineMatcher(query string, caseSensitive bool) *LineMatcher {
	m := newLineMatcher(query, !caseSensitive)
	return &m
}

// NewPreviewMatcher searches file text. A sixel marker in a file is
// literal text, even when a terminal would display an image at that cell.
func NewPreviewMatcher(query string, caseSensitive bool) *LineMatcher {
	m := NewLineMatcher(query, caseSensitive)
	m.literalMarkers = true
	return m
}

func newLineMatcher(query string, fold bool) LineMatcher {
	q := []byte(query)
	if fold {
		q = AppendSearchFold(nil, q)
	}
	return LineMatcher{query: q, fold: fold, pad: bytes.IndexByte(q, ' ') >= 0}
}

// Match calls fn for each match in a line of n cells, with index and the
// half-open column range of the match. cell returns the cell in column x, or
// nil for a blank one. A line shorter than width ends in blanks. Match reports
// false when fn did, which stops the search.
func (m *LineMatcher) Match(index, n, width int, cell func(x int) *uv.Cell, fn func(line, startCol, endCol int) bool) bool {
	m.reset()
	for x := range n {
		if c := cell(x); c != nil {
			m.add(unsafe.Slice(unsafe.StringData(c.Content), len(c.Content)), c.Width, x)
		} else {
			m.add(spaceByteSlice, 1, x)
		}
	}
	return m.find(index, n, width, fn)
}

func (m *LineMatcher) matchText(index, width int, cells []TextCell, fn func(line, startCol, endCol int) bool) bool {
	m.reset()
	for x, c := range cells {
		m.add(c.Content, c.Width, x)
	}
	return m.find(index, len(cells), width, fn)
}

func (m *LineMatcher) reset() {
	m.text, m.cellOfByte, m.cols = m.text[:0], m.cellOfByte[:0], m.cols[:0]
}

func (m *LineMatcher) add(content []byte, width, col int) {
	if width == 0 {
		return
	}
	k := int32(len(m.cols))
	m.cols = append(m.cols, int32(col))
	if len(content) == 1 && content[0] < utf8.RuneSelf {
		b := content[0]
		if m.fold {
			b = foldASCIIByte(b)
		}
		m.text = append(m.text, b)
		m.cellOfByte = append(m.cellOfByte, k)
		return
	}
	switch {
	case len(content) == 0 || !m.literalMarkers && isSixelMarkerBytes(content):
		m.text = append(m.text, ' ')
	case m.fold:
		m.text = AppendSearchFold(m.text, content)
	default:
		m.text = append(m.text, content...)
	}
	for len(m.cellOfByte) < len(m.text) {
		m.cellOfByte = append(m.cellOfByte, k)
	}
}

func (m *LineMatcher) find(index, n, width int, fn func(line, startCol, endCol int) bool) bool {
	if len(m.query) == 0 {
		return true
	}
	if m.pad {
		for ; n < width; n++ {
			m.add(spaceByteSlice, 1, n)
		}
	}
	m.cols = append(m.cols, int32(n))
	for at := 0; ; {
		idx := bytes.Index(m.text[at:], m.query)
		if idx < 0 {
			return true
		}
		start := at + idx
		at = start + len(m.query)
		if !fn(index, int(m.cols[m.cellOfByte[start]]), int(m.cols[m.cellOfByte[at-1]+1])) {
			return false
		}
	}
}

// WriteSelectedLine writes columns lo to hi of a line to buf as
// [Terminal.AppendScrollbackSelection] writes them. A negative hi is the end
// of the line. A line that wraps goes on in the next one, so it keeps its
// blanks and gets no newline, and with padded its last column is no text.
func WriteSelectedLine(buf *strings.Builder, line uv.Line, lo, hi int, wraps, padded bool) {
	writeSelectedLine(buf, len(line), lo, hi, wraps, padded, func(x int) (string, int) {
		return line[x].Content, line[x].Width
	})
}

func writeSelectedLine[T string | []byte](buf *strings.Builder, n, lo, hi int, wraps, padded bool, cell func(int) (T, int)) {
	if wraps && padded && n > 0 {
		n--
	}
	if hi < 0 || hi >= n {
		hi = n - 1
	}
	if !wraps {
		last := n - 1
		for last >= 0 {
			text, _ := cell(last)
			if len(text) != 0 && (len(text) != 1 || text[0] != ' ') {
				break
			}
			last--
		}
		hi = min(hi, last)
	}
	writeSelectedCells(buf, max(lo, 0), hi, cell)
	if !wraps {
		buf.WriteByte('\n')
	}
}

// WriteSelectedCells writes the text of columns lo to hi of a line to buf. A
// wide character is written whole when lo is its second column.
func WriteSelectedCells(buf *strings.Builder, line uv.Line, lo, hi int) {
	writeSelectedCells(buf, max(lo, 0), min(hi, len(line)-1), func(x int) (string, int) {
		return line[x].Content, line[x].Width
	})
}

func writeSelectedCells[T string | []byte](buf *strings.Builder, lo, hi int, cell func(int) (T, int)) {
	if lo > 0 && lo <= hi {
		text, width := cell(lo)
		_, prev := cell(lo - 1)
		if width == 0 && len(text) == 0 && prev > 1 {
			lo--
		}
	}
	covered := 0
	for x := lo; x <= hi; x++ {
		text, width := cell(x)
		if covered > 0 {
			covered--
			if len(text) == 0 {
				continue
			}
		}
		if len(text) == 0 {
			buf.WriteByte(' ')
			continue
		}
		buf.Write([]byte(text))
		if width > 1 {
			covered = width - 1
		}
	}
}
