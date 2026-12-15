package glint

// The Markdown scanner. A fenced code block is scanned by the language its
// info string names.

const (
	mdFence   = 0x8000 // outer: in a fence; bits 1-14 fence length, bit 0 tilde
	mdComment = 0x4000 // outer: in an HTML comment
)

func scanMarkdown(l *langDef, st State, s string, toks []Token) (State, []Token) {
	x := lx{s: s, toks: toks}
	st = mdLine(&x, st)
	x.emit(len(s), Text)
	return st, x.toks
}

// scanMarkdownNested is Markdown inside another language's region. It keeps
// its own state in mode and does not scan fenced code.
func scanMarkdownNested(l *langDef, st State, s string, toks []Token) (State, []Token) {
	in := mkState(0, st.mode(), 0, 0)
	x := lx{s: s, toks: toks}
	out := mdLine(&x, in)
	x.emit(len(s), Text)
	return mkState(out.outer(), 0, 0, 0), x.toks
}

func fenceAt(s string, i int) (n int, ch byte) {
	if i >= len(s) || (s[i] != '`' && s[i] != '~') {
		return 0, 0
	}
	ch = s[i]
	j := i
	for j < len(s) && s[j] == ch {
		j++
	}
	if j-i < 3 {
		return 0, 0
	}
	return j - i, ch
}

func mdLine(x *lx, st State) State {
	s := x.s
	if st.outer()&mdFence != 0 {
		flen := int(st.outer()>>1) & 0x3FFF
		ch := byte('`')
		if st.outer()&1 != 0 {
			ch = '~'
		}
		i := skipSpace(s, 0)
		if n, c := fenceAt(s, i); c == ch && n >= flen && skipSpace(s, i+n) == len(s) {
			x.emit(i, Text)
			x.emit(len(s), StringBacktick)
			return State{}
		}
		inner := st.sub()
		if inner == 0 || int(inner) >= len(langs) {
			x.emit(len(s), String)
			return st
		}
		in := mkState(st.mode(), 0, 0, st.aux())
		def := &langs[inner]
		var out State
		if def.nested != nil {
			out, x.toks = def.nested(def, in, s, x.toks)
		} else {
			out, x.toks = def.scan(def, in, s, x.toks)
		}
		x.end = len(s)
		if len(x.toks) > 0 {
			x.end = x.toks[len(x.toks)-1].End() - x.base
		}
		st = st.withModeAux(out.mode(), out.aux())
		return st
	}
	if st.outer()&mdComment != 0 {
		if j := blockEnd(x, 0, "-->", CommentMultiline); j < 0 {
			return st
		} else {
			mdInline(x, j)
			return State{}
		}
	}
	i := skipSpace(s, 0)
	x.emit(i, Text)
	if i >= len(s) {
		return State{}
	}
	if i < 4 {
		if n, ch := fenceAt(s, i); n > 0 {
			x.emit(i+n, StringBacktick)
			j := skipSpace(s, i+n)
			x.emit(j, Text)
			k := j
			for k < len(s) && !isSpace(s[k]) && s[k] != '{' && s[k] != ',' && (ch != '`' || s[k] != '`') {
				k++
			}
			lang := ByName(s[j:k])
			x.emit(k, NameLabel)
			x.emit(len(s), Text)
			o := uint16(mdFence | min(n, 0x3FFF)<<1)
			if ch == '~' {
				o |= 1
			}
			return mkState(0, o, lang, 0)
		}
	}
	switch b := s[i]; {
	case b == '#':
		j := i
		for j < len(s) && s[j] == '#' {
			j++
		}
		if j-i <= 6 && (j == len(s) || s[j] == ' ' || s[j] == '\t') {
			if j-i == 1 {
				x.emit(len(s), GenericHeading)
			} else {
				x.emit(len(s), GenericSubheading)
			}
			return State{}
		}
	case b == '>':
		for i < len(s) && (s[i] == '>' || s[i] == ' ') {
			if s[i] == '>' {
				x.emit(i+1, Keyword)
			} else {
				x.emit(i+1, Text)
			}
			i++
		}
	case b == '-' || b == '*' || b == '+' || b == '_':
		if isRule(s[i:], b) {
			x.emit(len(s), Punctuation)
			return State{}
		}
		if b != '_' && i+1 < len(s) && s[i+1] == ' ' {
			x.emit(i+1, Keyword)
			i++
			i = mdTask(x, i)
		}
	case isDigit(b):
		j := i
		for j < len(s) && isDigit(s[j]) && j-i < 10 {
			j++
		}
		if j < len(s) && (s[j] == '.' || s[j] == ')') && (j+1 == len(s) || s[j+1] == ' ') {
			x.emit(j+1, Keyword)
			i = mdTask(x, j+1)
		}
	case b == '=':
		if isRule(s[i:], '=') {
			x.emit(len(s), GenericHeading)
			return State{}
		}
	}
	if hasAt(s, i, "<!--") {
		if j := blockEnd(x, i+4, "-->", CommentMultiline); j < 0 {
			return mkState(0, mdComment, 0, 0)
		} else {
			i = j
		}
	}
	mdInline(x, i)
	return State{}
}

func isRule(s string, b byte) bool {
	n := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case b:
			n++
		case ' ', '\t':
		default:
			return false
		}
	}
	return n >= 3
}

func mdTask(x *lx, i int) int {
	s := x.s
	j := skipSpace(s, i)
	if j+2 < len(s) && s[j] == '[' && s[j+2] == ']' && (s[j+1] == ' ' || s[j+1] == 'x' || s[j+1] == 'X') {
		x.emit(j, Text)
		x.emit(j+3, Keyword)
		return j + 3
	}
	return i
}

// mdInline scans inline marks from i to the line end.
func mdInline(x *lx, i int) {
	s := x.s
	for i < len(s) {
		b := s[i]
		switch b {
		case '\\':
			if i+1 < len(s) && isPunctByte(s[i+1]) {
				x.emit(i+2, StringEscape)
				i += 2
				continue
			}
		case '`':
			n := 0
			for i+n < len(s) && s[i+n] == '`' {
				n++
			}
			if j := closeRun(s, i+n, '`', n); j > 0 {
				x.emit(j, StringBacktick)
				i = j
				continue
			}
			x.emit(i+n, Text)
			i += n
			continue
		case '*', '_', '~':
			n := 0
			for i+n < len(s) && s[i+n] == b && n < 3 {
				n++
			}
			if b == '~' && n != 2 {
				break
			}
			if b == '_' && i > 0 && isWord(s[i-1]) {
				break
			}
			if i+n < len(s) && !isSpace(s[i+n]) {
				if j := closeRun(s, i+n, b, n); j > 0 && !isSpace(s[j-n-1]) {
					if b == '_' && j < len(s) && isWord(s[j]) {
						break
					}
					cls := GenericEmph
					switch {
					case b == '~':
						cls = GenericDeleted
					case n >= 2:
						cls = GenericStrong
					}
					x.emit(j, cls)
					i = j
					continue
				}
			}
		case '[', '!':
			if j := mdLink(x, i); j > i {
				i = j
				continue
			}
		case '<':
			if j := mdAngle(x, i); j > i {
				i = j
				continue
			}
		}
		// Plain text runs to the next byte that may open a span.
		j := i + 1
		for j < len(s) && !mdOpens(s[j]) {
			j++
		}
		x.emit(j, Text)
		i = j
	}
}

func mdOpens(b byte) bool {
	switch b {
	case '\\', '`', '*', '_', '~', '[', '!', '<':
		return true
	}
	return false
}

func isPunctByte(b byte) bool {
	return b > ' ' && b < 0x7F && !isWord(b)
}

// closeRun returns the index after the next run of exactly n bytes b at or
// after i, or 0.
func closeRun(s string, i int, b byte, n int) int {
	for j := i; j < len(s); j++ {
		if s[j] == '\\' && b != '`' {
			j++
			continue
		}
		if s[j] != b {
			continue
		}
		k := j
		for k < len(s) && s[k] == b {
			k++
		}
		if k-j == n && j > i {
			return k
		}
		j = k - 1
	}
	return 0
}

func mdLink(x *lx, i int) int {
	s := x.s
	j := i
	if s[j] == '!' {
		j++
		if j >= len(s) || s[j] != '[' {
			return i
		}
	}
	e := matchClose(s, j, '[', ']')
	if e <= j+1 || e > len(s) || s[e-1] != ']' {
		return i
	}
	if e < len(s) && (s[e] == '(' || s[e] == '[') {
		cl := byte(')')
		if s[e] == '[' {
			cl = ']'
		}
		u := e + 1
		for u < len(s) && s[u] != cl {
			u++
		}
		if u >= len(s) {
			return i
		}
		x.emit(j+1, Punctuation)
		x.emit(e-1, NameTag)
		x.emit(e+1, Punctuation)
		x.emit(u, NameAttribute)
		x.emit(u+1, Punctuation)
		return u + 1
	}
	if e < len(s) && s[e] == ':' && i == skipSpace(s, 0) {
		x.emit(e, NameLabel)
		x.emit(e+1, Punctuation)
		k := skipSpace(s, e+1)
		x.emit(k, Text)
		u := k
		for u < len(s) && !isSpace(s[u]) {
			u++
		}
		x.emit(u, NameAttribute)
		return u
	}
	return i
}

func mdAngle(x *lx, i int) int {
	s := x.s
	j := i + 1
	if j < len(s) && (isAlpha(s[j]) || s[j] == '/') {
		k := j
		for k < len(s) && s[k] != '>' && s[k] != '<' && s[k] != ' ' {
			k++
		}
		word := s[j:k]
		if hasAt(word, 0, "http") || hasAt(word, 0, "mailto:") {
			if k < len(s) && s[k] == '>' {
				x.emit(i+1, Punctuation)
				x.emit(k, NameAttribute)
				x.emit(k+1, Punctuation)
				return k + 1
			}
			return i
		}
		e := i + 1
		for e < len(s) && s[e] != '>' {
			e++
		}
		if e >= len(s) {
			return i
		}
		n := j
		if s[n] == '/' {
			n++
		}
		m := n
		for m < len(s) && (isWord(s[m]) || s[m] == '-') {
			m++
		}
		if m == n {
			return i
		}
		x.emit(n, Punctuation)
		x.emit(m, NameTag)
		x.emit(e, NameAttribute)
		x.emit(e+1, Punctuation)
		return e + 1
	}
	return i
}
