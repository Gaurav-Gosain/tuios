//go:build ghostty

package vt

import (
	"math"
	"strings"
	"unicode/utf8"

	gh "go.mitchellh.com/libghostty"
)

// AppendScrollbackText writes the main screen's history to buf as plain text,
// oldest line first, each line followed by a newline: what ScrollbackRows and
// uv.Line.String give for every line.
//
// The text comes from the library's formatter. Reading the history line by
// line goes through one GridRef per cell, which for a full 10000-line history
// at 80 columns took about 200 ms, under the terminal's lock. A pending
// wait-for window-output captures that often, so on a flooding pane the lock
// was held most of the time and the flood ran 200 times slower. The formatter
// and the checks below take a few milliseconds.
//
// The formatter trims every trailing space, and uv.Line.String keeps a
// trailing space that has a style or a link. So a row that may end in one is
// read cell by cell, as before: a row whose VT form prints a space while an
// SGR attribute is set after its last other character, and a row the library
// says holds a hyperlink. The formatter also leaves out blank rows at the end
// of the history, which are read back one by one. When its text does not
// line up with the rows, the whole history is read line by line instead, so a
// change in the library's output cannot shift lines.
func (t *GhosttyTerminal) AppendScrollbackText(buf *strings.Builder) {
	t.AppendScrollbackTextFrom(buf, 0)
}

// AppendScrollbackTextFrom appends the history from row index from.
func (t *GhosttyTerminal) AppendScrollbackTextFrom(buf *strings.Builder, from int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.flushRestoreLocked()
	src, from, end := t.historyRangeLocked(from, math.MaxInt)
	if src == nil {
		return
	}
	if text, ok := t.historyTextLocked(src, from, end-from); ok {
		buf.Grow(len(text) + 1 + t.height*(t.width+1))
		buf.WriteString(text)
		buf.WriteByte('\n')
		return
	}
	for i := from; i < end; i++ {
		buf.WriteString(t.readHistoryLineLocked(src, i).String())
		buf.WriteByte('\n')
	}
}

func (t *GhosttyTerminal) historyTextLocked(src *gh.Terminal, from, n int) (string, bool) {
	if n <= 0 || t.width <= 0 {
		return "", false
	}
	start, err := src.GridRef(gh.Point{Tag: gh.PointTagHistory, X: 0, Y: uint32(from + t.historyStart)})
	if err != nil || start == nil {
		return "", false
	}
	end, err := src.GridRef(gh.Point{Tag: gh.PointTagHistory, X: uint16(t.width - 1), Y: uint32(from + t.historyStart + n - 1)})
	if err != nil || end == nil {
		return "", false
	}
	sel := &gh.Selection{Start: *start, End: *end}
	text, err := formatSelection(src, sel, gh.FormatterFormatPlain)
	if err != nil {
		return "", false
	}
	styled, err := formatSelection(src, sel, gh.FormatterFormatVT)
	if err != nil {
		return "", false
	}
	exact, ok := styledTailRows(styled, n)
	if !ok {
		return "", false
	}
	got := strings.Count(text, "\n") + 1
	if got > n {
		return "", false
	}
	for i := range n {
		if exact[i] {
			continue
		}
		ref, err := src.GridRef(gh.Point{Tag: gh.PointTagHistory, Y: uint32(from + t.historyStart + i)})
		if err != nil || ref == nil {
			return "", false
		}
		row, err := ref.Row()
		if err != nil || row == nil {
			return "", false
		}
		if link, err := row.Hyperlink(); err != nil || link {
			exact[i] = true
		}
	}
	for i := got; i < n; i++ {
		if t.readHistoryLineLocked(src, from+i).String() != "" {
			return "", false
		}
		exact[i] = false
	}
	var lines []string
	for i := range got {
		if !exact[i] {
			continue
		}
		if lines == nil {
			lines = strings.Split(text, "\n")
		}
		lines[i] = t.readHistoryLineLocked(src, from+i).String()
	}
	if lines != nil {
		text = strings.Join(lines, "\n")
	}
	return text + strings.Repeat("\n", n-got), true
}

func styledTailRows(vt string, n int) (marks []bool, ok bool) {
	marks = make([]bool, n)
	row, set, tail := 0, false, false
	for i := 0; i < len(vt); {
		c := vt[i]
		switch {
		case c == '\r' && i+1 < len(vt) && vt[i+1] == '\n':
			if row >= n {
				return nil, false
			}
			marks[row] = tail
			row, tail = row+1, false
			i += 2
		case c == 0x1b:
			var final byte
			i, final = skipVTEscape(vt, i, &set)
			if set && (final == 'X' || final == 'C') {
				tail = true
			}
		case c == ' ':
			if set {
				tail = true
			}
			i++
		default:
			_, size := utf8.DecodeRuneInString(vt[i:])
			tail = false
			i += size
		}
	}
	if row >= n {
		return nil, false
	}
	marks[row] = tail
	return marks, true
}

func skipVTEscape(vt string, i int, set *bool) (int, byte) {
	if i+1 >= len(vt) {
		return len(vt), 0
	}
	switch vt[i+1] {
	case '[':
		j := i + 2
		for j < len(vt) && (vt[j] < 0x40 || vt[j] > 0x7e) {
			j++
		}
		if j >= len(vt) {
			return len(vt), 0
		}
		if vt[j] == 'm' {
			params := vt[i+2 : j]
			*set = params != "" && params != "0"
		}
		return j + 1, vt[j]
	case ']', 'P', '_', '^', 'X':
		for j := i + 2; j < len(vt); j++ {
			if vt[j] == 0x07 {
				return j + 1, 0
			}
			if vt[j] == 0x1b && j+1 < len(vt) && vt[j+1] == '\\' {
				return j + 2, 0
			}
		}
		return len(vt), 0
	default:
		return i + 2, 0
	}
}

func formatSelection(src *gh.Terminal, sel *gh.Selection, format gh.FormatterFormat) (string, error) {
	f, err := gh.NewFormatter(src,
		gh.WithFormatterFormat(format),
		gh.WithFormatterSelection(sel),
		gh.WithFormatterTrim(true),
		gh.WithFormatterUnwrap(false),
		gh.WithFormatterExtras(gh.FormatterExtrasNone))
	if err != nil {
		return "", err
	}
	defer f.Close()
	return f.FormatString()
}
