package cellstr

import "strings"

// WrapOptions changes how Wrap breaks lines.
type WrapOptions struct {
	// Hard breaks lines at the width limit and ignores word boundaries. In
	// this mode spaces stay where they are.
	Hard bool
}

// Wrap breaks s into lines of at most n cells. A newline in s always ends a
// line. In word mode a line breaks at a space, the spaces at the break are
// dropped, and a word wider than n is broken at the limit. Colours and
// hyperlinks carry across breaks: a line that ends inside a style closes it,
// and the next line opens it again. A wide character never splits. With n
// below 1, Wrap returns the lines of s as they are.
func Wrap(s string, n int, o WrapOptions) []string {
	w := wrapper{s: s, n: n, spaceStart: -1, wordStart: -1}
	if n < 1 {
		return strings.Split(s, "\n")
	}
	i := 0
	for i < len(s) {
		c := s[i]
		switch {
		case c == '\n':
			w.flushWord()
			end := w.trailEnd(i)
			w.endLine(end)
			if w.hasEsc {
				w.carry(w.s[end:i])
			}
			i++
			w.startLine(i)
		case c == 0x1b:
			w.hasEsc = true
			if w.wordStart < 0 {
				w.wordStart = i
			}
			i += escLen(s, i)
		case c < 0x20 || c == 0x7f:
			if w.wordStart < 0 {
				w.wordStart = i
			}
			i++
		case c == ' ' && !o.Hard:
			w.flushWord()
			if w.spaceStart < 0 {
				w.spaceStart = i
			}
			w.spaceW++
			i++
		default:
			if !o.Hard && c > ' ' && c < 0x7f {
				j := i + 1
				for j < len(s) && s[j] > ' ' && s[j] < 0x7f {
					j++
				}
				if j < len(s) && s[j] >= 0x80 {
					j--
				}
				if run := j - i; run > 1 && w.wordW+run <= n {
					if w.wordStart < 0 {
						w.wordStart = i
					}
					w.wordW += run
					i = j
					if w.lineW+w.spaceW+w.wordW > n && w.lineW+w.spaceW > 0 {
						end := w.wordStart
						if w.spaceStart >= 0 {
							end = w.spaceStart
						}
						w.endLine(end)
						if w.hasEsc {
							w.carry(w.s[end:w.wordStart])
						}
						w.lineStart = w.wordStart
						w.prefix = w.st.prefix()
						w.lineW, w.spaceW, w.spaceStart = 0, 0, -1
					}
					continue
				}
			}
			size, cw := 1, 1
			if c >= 0x80 || (i+1 < len(s) && s[i+1] >= 0x80) {
				size, cw = cluster(s[i:])
			}
			if o.Hard {
				if w.lineW+cw > n && w.lineW > 0 {
					w.endLine(i)
					w.startLine(i)
				}
				w.lineW += cw
				i += size
				continue
			}
			if w.wordW+cw > n && w.wordW > 0 {
				w.flushWordBreaking()
				w.endLine(i)
				w.startLine(i)
			}
			if w.wordStart < 0 {
				w.wordStart = i
			}
			w.wordW += cw
			i += size
			if w.lineW+w.spaceW+w.wordW > n && w.lineW+w.spaceW > 0 {
				end := w.wordStart
				if w.spaceStart >= 0 {
					end = w.spaceStart
				}
				w.endLine(end)
				if w.hasEsc {
					w.carry(w.s[end:w.wordStart])
				}
				w.lineStart = w.wordStart
				w.prefix = w.st.prefix()
				w.lineW, w.spaceW, w.spaceStart = 0, 0, -1
			}
		}
	}
	w.flushWord()
	w.endLine(w.trailEnd(len(s)))
	return w.lines
}

type wrapper struct {
	s     string
	n     int
	lines []string

	lineStart int
	lineW     int
	prefix    string

	spaceStart int
	spaceW     int
	wordStart  int
	wordW      int

	st     sgrState
	hasEsc bool
}

func (w *wrapper) startLine(i int) {
	w.lineStart = i
	w.lineW = 0
	w.prefix = w.st.prefix()
	w.spaceStart, w.spaceW = -1, 0
	w.wordStart, w.wordW = -1, 0
}

func (w *wrapper) flushWord() {
	if w.wordStart >= 0 {
		if w.wordW > 0 || w.spaceStart < 0 {
			w.lineW += w.spaceW + w.wordW
			w.spaceStart, w.spaceW = -1, 0
		}
		w.wordStart, w.wordW = -1, 0
	}
}

func (w *wrapper) flushWordBreaking() {
	if w.lineW+w.spaceW > 0 && w.wordStart >= 0 {
		end := w.wordStart
		if w.spaceStart >= 0 {
			end = w.spaceStart
		}
		ws := w.wordStart
		w.endLine(end)
		w.carry(w.s[end:ws])
		w.lineStart = ws
		w.prefix = w.st.prefix()
	}
	w.lineW = w.wordW
	w.spaceStart, w.spaceW = -1, 0
	w.wordStart, w.wordW = -1, 0
}

func (w *wrapper) trailEnd(i int) int {
	if w.wordStart < 0 && w.spaceStart >= 0 && w.lineW+w.spaceW > w.n {
		return w.spaceStart
	}
	return i
}

func (w *wrapper) endLine(end int) {
	body := w.s[w.lineStart:end]
	if w.hasEsc {
		w.carry(body)
	}
	suffix := w.st.suffix()
	if w.prefix == "" && suffix == "" {
		w.lines = append(w.lines, body)
		return
	}
	var b strings.Builder
	b.Grow(len(w.prefix) + len(body) + len(suffix))
	b.WriteString(w.prefix)
	b.WriteString(body)
	b.WriteString(suffix)
	w.lines = append(w.lines, b.String())
}

func (w *wrapper) carry(s string) {
	for k := 0; ; {
		j := strings.IndexByte(s[k:], 0x1b)
		if j < 0 {
			return
		}
		k += j
		n := escLen(s, k)
		w.st.apply(s[k : k+n])
		k += n
	}
}

type sgrState struct {
	sgr  []string
	link string
}

func (t *sgrState) apply(seq string) {
	if len(seq) >= 3 && seq[1] == '[' && seq[len(seq)-1] == 'm' {
		p := seq[2 : len(seq)-1]
		for i := 0; i < len(p); i++ {
			if c := p[i]; c < '0' || c > ';' {
				return
			}
		}
		switch {
		case p == "" || p == "0":
			t.sgr = t.sgr[:0]
		case strings.HasPrefix(p, "0;") || strings.HasPrefix(p, ";"):
			t.sgr = append(t.sgr[:0], seq)
		default:
			t.sgr = append(t.sgr, seq)
		}
		return
	}
	if strings.HasPrefix(seq, "\x1b]8;") {
		body := strings.TrimSuffix(strings.TrimSuffix(seq[4:], "\x1b\\"), "\a")
		if k := strings.IndexByte(body, ';'); k >= 0 && body[k+1:] != "" {
			t.link = seq
		} else {
			t.link = ""
		}
	}
}

func (t *sgrState) prefix() string {
	switch {
	case len(t.sgr) == 0:
		return t.link
	case len(t.sgr) == 1 && t.link == "":
		return t.sgr[0]
	}
	n := len(t.link)
	for _, s := range t.sgr {
		n += len(s)
	}
	var b strings.Builder
	b.Grow(n)
	for _, s := range t.sgr {
		b.WriteString(s)
	}
	b.WriteString(t.link)
	return b.String()
}

func (t *sgrState) suffix() string {
	switch {
	case len(t.sgr) > 0 && t.link != "":
		return "\x1b[m\x1b]8;;\x1b\\"
	case len(t.sgr) > 0:
		return "\x1b[m"
	case t.link != "":
		return "\x1b]8;;\x1b\\"
	}
	return ""
}
