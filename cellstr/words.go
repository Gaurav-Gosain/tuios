package cellstr

import (
	"iter"
	"strings"
)

// WrapWords joins words with one space and starts a line before a word that
// does not fit. A nonempty tail cuts long words. An empty tail keeps them whole.
func WrapWords(words iter.Seq[string], width int, tail string) []string {
	width = max(1, width)
	var lines []string
	var line strings.Builder
	col := 0
	for word := range words {
		w := Width(word)
		if col > 0 && col+1+w > width {
			lines = append(lines, line.String())
			line.Reset()
			col = 0
		}
		if col > 0 {
			line.WriteByte(' ')
			col++
		}
		if w > width && tail != "" {
			word, w = CutMeasured(word, width, tail)
		}
		line.WriteString(word)
		col += w
	}
	if line.Len() != 0 {
		lines = append(lines, line.String())
	}
	return lines
}

func wrapStyledCore(n, width int, hasGap bool, text func(int) (string, bool), onPart func(int, string), onGap func(int), onFlush func()) {
	width = max(1, width)
	type piece struct {
		index int
		s     string
		w     int
	}
	var word []piece
	var gaps []piece
	col, wordW, spaces := 0, 0, 0
	hasLine, flushed := false, false
	flush := func() {
		onFlush()
		gaps = gaps[:0]
		col, spaces = 0, 0
		hasLine, flushed = false, true
	}
	emit := func() {
		if len(word) == 0 {
			return
		}
		if col > 0 && col+spaces+wordW > width {
			flush()
		}
		if col > 0 && spaces > 0 {
			if hasGap {
				onGap(word[0].index)
				hasLine = true
			} else {
				for _, g := range gaps {
					onPart(g.index, g.s)
					hasLine = true
				}
				gaps = gaps[:0]
			}
			col += spaces
		}
		for _, p := range word {
			for col+p.w > width {
				room := max(width-col, 0)
				end, w := room, room
				if p.w != len(p.s) {
					end, w, _ = scanTo(p.s, 0, 0, room)
				}
				if w == 0 && col == 0 && end < len(p.s) {
					size, cells, _ := Next(p.s[end:])
					end += size
					w = cells
				}
				if end != 0 {
					onPart(p.index, p.s[:end])
					hasLine = true
				}
				p.s, p.w = p.s[end:], p.w-w
				if p.s == "" {
					col += w
					break
				}
				flush()
			}
			if p.s != "" {
				onPart(p.index, p.s)
				hasLine = true
				col += p.w
			}
		}
		word = word[:0]
		wordW, spaces = 0, 0
	}
	for i := range n {
		s, literal := text(i)
		for s != "" {
			j := 0
			for j < len(s) && s[j] != '\n' && (literal || s[j] != ' ') {
				j++
			}
			if j > 0 {
				w := Width(s[:j])
				word = append(word, piece{i, s[:j], w})
				wordW += w
				s = s[j:]
			}
			if s == "" {
				break
			}
			emit()
			if s[0] == '\n' {
				flush()
				s = s[1:]
				continue
			}
			nsp := len(s) - len(strings.TrimLeft(s, " "))
			if col == 0 {
				s = s[nsp:]
				continue
			}
			if hasGap {
				spaces = 1
			} else {
				spaces += nsp
				gaps = append(gaps, piece{index: i, s: s[:nsp]})
			}
			s = s[nsp:]
		}
	}
	emit()
	if hasLine || !flushed {
		flush()
	}
}

// WrapStyled wraps styled text at spaces, newlines and grapheme boundaries.
// Text supplies a run and says whether its spaces belong to the word.
// Part copies the style to a substring. Gap can replace a group of ordinary
// spaces with one styled space. A nil gap keeps the original spaces.
func WrapStyled[T any](runs []T, width int, text func(T) (string, bool), part func(T, string) T, gap func(T, T) T) [][]T {
	var lines [][]T
	line := make([]T, 0, min(max(1, width), 16))
	wrapStyledCore(
		len(runs),
		width,
		gap != nil,
		func(i int) (string, bool) { return text(runs[i]) },
		func(i int, s string) { line = append(line, part(runs[i], s)) },
		func(next int) { line = append(line, gap(line[len(line)-1], runs[next])) },
		func() {
			lines = append(lines, line[:len(line):len(line)])
			line = line[len(line):]
		},
	)
	return lines
}
