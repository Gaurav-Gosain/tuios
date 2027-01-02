package loom

import (
	"slices"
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

func plainASCII(spans []span) bool {
	for _, s := range spans {
		for i := range len(s.text) {
			if c := s.text[i]; c < ' ' || c > '~' {
				return false
			}
		}
	}
	return true
}

func fitsOneLine(spans []span, w int, mode wrapMode) bool {
	return mode == wrapNone || w <= 0 || spansLen(spans) <= w
}

func wrap(spans []span, w int, mode wrapMode) []line {
	for _, s := range spans {
		if strings.IndexByte(s.text, '\r') >= 0 {
			return wrapAtoms(spans, w, mode)
		}
	}
	p := wrapper{w: w, mode: mode}
	var row []span
	for _, s := range spans {
		for {
			at := strings.IndexByte(s.text, '\n')
			if at < 0 {
				break
			}
			p.row(append(row, span{text: s.text[:at], st: s.st}), true)
			row, s.text = row[:0], s.text[at+1:]
		}
		if s.text != "" {
			row = append(row, s)
		}
	}
	if len(row) > 0 || len(p.lines) == 0 {
		p.row(row, false)
	}
	return p.lines
}

type wrapper struct {
	w     int
	mode  wrapMode
	lines []line
	first int
	at    int
}

func (p *wrapper) row(spans []span, ended bool) {
	p.first, p.at = 0, 0
	switch {
	case !plainASCII(spans):
		p.atoms(atomize(spans), spans, ended)
	case fitsOneLine(spans, p.w, p.mode) && !(p.trims() && startsWithSpace(spans)):
		p.add(spans, 0, spansLen(spans))
	default:
		p.bytes(spans, ended)
	}
}

func (p *wrapper) trims() bool {
	return p.mode != wrapNone && len(p.lines) > 0 && len(p.lines[len(p.lines)-1]) > 0
}

func (p *wrapper) add(spans []span, from, to int) {
	for p.first < len(spans) && p.at+len(spans[p.first].text) <= from {
		p.at += len(spans[p.first].text)
		p.first++
	}
	last, at := p.first, p.at
	for last < len(spans) && at < to {
		at += len(spans[last].text)
		last++
	}
	if from >= to || last == p.first {
		p.lines = append(p.lines, nil)
		return
	}
	l := make(line, 0, last-p.first)
	at = p.at
	for _, s := range spans[p.first:last] {
		lo, hi := max(from-at, 0), min(to-at, len(s.text))
		if lo < hi {
			l = append(l, span{text: s.text[lo:hi], st: s.st})
		}
		at += len(s.text)
	}
	p.lines = append(p.lines, l)
}

func (p *wrapper) bytes(spans []span, ended bool) {
	i, start, end, space := 0, 0, 0, -1
	next := 0
	for si, s := range spans {
		next += len(s.text)
		for k := range len(s.text) {
			blank := s.text[k] == ' '
			if p.mode != wrapNone && p.w > 0 && end-start >= p.w {
				switch {
				case blank:
					p.add(spans, start, trimEnd(spans[:si+1], next, start, end))
					i++
					start, end, space = i, i, -1
					continue
				case p.mode == wrapWord && space >= 0:
					p.add(spans, start, trimEnd(spans[:si+1], next, start, space))
					start, space = space+1, -1
				case end > start:
					p.add(spans, start, end)
					start, space = end, -1
				}
			}
			i++
			if blank && start == end && p.trims() {
				start, end = i, i
				continue
			}
			end = i
			if blank {
				space = i - 1
			}
		}
	}
	if ended || end > start {
		p.add(spans, start, end)
	}
}

func trimEnd(spans []span, at, start, end int) int {
	for i := len(spans) - 1; i >= 0 && end > start; i-- {
		at -= len(spans[i].text)
		for end > start && end > at {
			if spans[i].text[end-at-1] != ' ' {
				return end
			}
			end--
		}
	}
	return end
}

func spansLen(spans []span) int {
	n := 0
	for _, s := range spans {
		n += len(s.text)
	}
	return n
}

func startsWithSpace(spans []span) bool {
	for _, s := range spans {
		if s.text != "" {
			return s.text[0] == ' '
		}
	}
	return false
}

func wrapAtoms(spans []span, w int, mode wrapMode) []line {
	p := wrapper{w: w, mode: mode}
	atoms := atomize(spans)
	for {
		at := slices.IndexFunc(atoms, func(a atom) bool { return a.g == "\n" })
		if at < 0 {
			break
		}
		p.atoms(atoms[:at], spans, true)
		atoms = atoms[at+1:]
	}
	if len(atoms) > 0 || len(p.lines) == 0 {
		p.atoms(atoms, spans, false)
	}
	return p.lines
}

func (p *wrapper) atoms(atoms []atom, spans []span, ended bool) {
	var cur []atom
	curW, lastSpace := 0, -1
	push := func(soft bool) {
		if soft {
			for len(cur) > 0 && cur[len(cur)-1].g == " " {
				cur = cur[:len(cur)-1]
			}
		}
		p.lines = append(p.lines, joinAtoms(cur, spans))
		cur, curW, lastSpace = nil, 0, -1
	}
	for _, a := range atoms {
		if p.mode != wrapNone && p.w > 0 && curW+a.w > p.w {
			switch {
			case a.g == " ":
				push(true)
				continue
			case p.mode == wrapWord && lastSpace >= 0:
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
		if a.g == " " && len(cur) == 0 && p.trims() {
			continue
		}
		cur = append(cur, a)
		curW += a.w
		if a.g == " " {
			lastSpace = len(cur) - 1
		}
	}
	if ended || len(cur) > 0 || len(p.lines) == 0 {
		push(false)
	}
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
