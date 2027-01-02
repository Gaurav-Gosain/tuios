package loom

import (
	"strings"
	"unicode/utf8"
)

type span struct {
	text string
	st   style
}

type line []span

func (l line) width() int {
	n := 0
	for _, s := range l {
		n += width(s.text)
	}
	return n
}

type wrapMode uint8

const (
	wrapWord wrapMode = iota
	wrapChar
	wrapNone
)

type atom struct {
	g  string
	w  int
	si int
}

func atomize(spans []span) []atom {
	n := 0
	for _, s := range spans {
		n += utf8.RuneCountInString(s.text)
	}
	out := make([]atom, 0, n)
	for i, s := range spans {
		t := s.text
		for t != "" {
			if t[0] == '\n' {
				out = append(out, atom{g: "\n", si: i})
				t = t[1:]
				continue
			}
			if t[0] == '\t' {
				out = append(out, atom{g: " ", w: 1, si: i})
				t = t[1:]
				continue
			}
			g, w := nextGrapheme(&t)
			if w == 0 {
				continue
			}
			out = append(out, atom{g: g, w: w, si: i})
		}
	}
	return out
}

func fitsOneLine(spans []span, w int, mode wrapMode) bool {
	n := 0
	for _, s := range spans {
		for i := range len(s.text) {
			if c := s.text[i]; c < ' ' || c > '~' {
				return false
			}
		}
		n += len(s.text)
	}
	return mode == wrapNone || w <= 0 || n <= w
}

func wrap(spans []span, w int, mode wrapMode) []line {
	if fitsOneLine(spans, w, mode) {
		var l line
		for _, s := range spans {
			if s.text != "" {
				l = append(l, s)
			}
		}
		return []line{l}
	}
	return wrapAtoms(spans, w, mode)
}

func wrapAtoms(spans []span, w int, mode wrapMode) []line {
	atoms := atomize(spans)
	var rows [][]atom
	var cur []atom
	curW, lastSpace := 0, -1
	push := func(soft bool) {
		if soft {
			for len(cur) > 0 && cur[len(cur)-1].g == " " {
				cur = cur[:len(cur)-1]
			}
		}
		rows = append(rows, cur)
		cur, curW, lastSpace = nil, 0, -1
	}
	for _, a := range atoms {
		if a.g == "\n" {
			push(false)
			continue
		}
		if mode != wrapNone && w > 0 && curW+a.w > w {
			switch {
			case a.g == " ":
				push(true)
				continue
			case mode == wrapWord && lastSpace >= 0:
				rest := append([]atom(nil), cur[lastSpace+1:]...)
				cur = cur[:lastSpace]
				push(true)
				cur = rest
				for _, r := range rest {
					curW += r.w
				}
			case len(cur) > 0:
				push(false)
			}
		}
		if a.g == " " && len(cur) == 0 && len(rows) > 0 && mode != wrapNone {
			if prev := rows[len(rows)-1]; len(prev) > 0 {
				continue
			}
		}
		cur = append(cur, a)
		curW += a.w
		if a.g == " " {
			lastSpace = len(cur) - 1
		}
	}
	if len(cur) > 0 || len(rows) == 0 {
		push(false)
	}
	out := make([]line, len(rows))
	for i, r := range rows {
		out[i] = joinAtoms(r, spans)
	}
	return out
}

func joinAtoms(atoms []atom, spans []span) line {
	var out line
	var b strings.Builder
	cur := -1
	flush := func() {
		if cur >= 0 && b.Len() > 0 {
			out = append(out, span{text: b.String(), st: spans[cur].st})
		}
		b.Reset()
	}
	for _, a := range atoms {
		if a.si != cur {
			flush()
			cur = a.si
		}
		b.WriteString(a.g)
	}
	flush()
	return out
}

type textAlign uint8

const (
	alignLeft textAlign = iota
	alignCenter
	alignRight
)

func (c *canvas) drawLine(x, y, w int, l line, al textAlign) {
	if w <= 0 {
		return
	}
	lw := l.width()
	if lw > w {
		l = cutLine(l, w, c.g.ellipsis)
		lw = l.width()
	}
	switch al {
	case alignCenter:
		x += (w - lw) / 2
	case alignRight:
		x += w - lw
	}
	for _, s := range l {
		x = c.text(x, y, s.text, s.st, -1)
	}
}

func cutLine(l line, w int, ellipsis string) line {
	ew := width(ellipsis)
	if w < ew {
		return nil
	}
	var out line
	used := 0
	for _, s := range l {
		sw := width(s.text)
		if used+sw <= w-ew {
			out = append(out, s)
			used += sw
			continue
		}
		cut := truncate(s.text, w-ew-used, "")
		out = append(out, span{text: cut + ellipsis, st: s.st})
		return out
	}
	return out
}

func plainLine(s string, st style) line { return line{{text: s, st: st}} }
