package glint

const (
	mkText = iota
	mkTag
	mkDQ
	mkSQ
	mkComment
	mkDecl
	mkCDATA
	mkScript
	mkStyle
)

const (
	mkEmbed = 1 << iota
	mkInterp
	mkPlain
)

const mkScriptTag = 1 << 4
const mkStyleTag = 1 << 5

func scanMarkup(l *langDef, st State, s string, toks []Token) (State, []Token) {
	x := lx{s: s, toks: toks}
	m := st.outer()
	inner := mkState(st.mode(), 0, 0, st.aux())
	i := 0
	t := l.tmpl
	if t != nil && t.front != 0 && st == (State{}) && isFence(s) {
		x.emit(len(s), Punctuation)
		return mkState(0, mkFront, 0, 0), x.toks
	}
	for i < len(s) {
		switch m & 0xF {
		case mkTmpl:
			i = tmplRun(&x, t, &inner, i, &m, int(m>>8&0xF), true)
		case mkFront:
			tmplFront(&x, t, &inner, &m)
			i = len(s)
		case mkScript, mkStyle:
			close := "</script"
			def := &langs[l.embed]
			if m&0xF == mkStyle {
				close, def = "</style", &langs[langCSS]
			}
			j := indexFold(s, i, close)
			end := j
			if j < 0 {
				end = len(s)
			}
			inner, x.toks = scanNested(def, inner, s[i:end], x.toks, i)
			x.end = end
			if j < 0 {
				return mkState(inner.mode(), m, 0, inner.aux()), x.toks
			}
			inner, m, i = State{}, mkText, j
		case mkComment, mkDecl, mkCDATA:
			close, cls := "-->", Comment
			if m == mkDecl {
				close, cls = ">", CommentPreproc
			} else if m == mkCDATA {
				close, cls = "]]>", CommentPreproc
			}
			j := indexAt(s, i, close)
			if j < 0 {
				x.emit(len(s), cls)
				return mkState(0, m, 0, 0), x.toks
			}
			i = j + len(close)
			x.emit(i, cls)
			m = mkText
		case mkDQ, mkSQ:
			q := byte('"')
			if m&0xF == mkSQ {
				q = '\''
			}
			j := indexByteAt(s, i, q)
			if t != nil {
				if k, at := tmplIn(t, s, i, j); k >= 0 {
					x.emit(at, String)
					i = tmplRun(&x, t, &inner, at, &m, k, false)
					continue
				}
			}
			if j < 0 {
				x.emit(len(s), String)
				return mkState(0, m, 0, 0), x.toks
			}
			i = j + 1
			x.emit(i, String)
			m = mkTag | m&^0xF
		case mkTag:
			if t != nil {
				if k := t.at(s, i); k >= 0 {
					i = tmplRun(&x, t, &inner, i, &m, k, false)
					continue
				}
			}
			i = markupTag(&x, i, &m)
		default:
			if t != nil {
				end := indexAnyAt(s, i)
				if l.conf&mkPlain != 0 {
					end = -1
				}
				if k, at := tmplIn(t, s, i, end); k >= 0 {
					x.emit(at, Text)
					i = tmplRun(&x, t, &inner, at, &m, k, false)
					continue
				}
				if l.conf&mkPlain != 0 {
					x.emit(len(s), Text)
					i = len(s)
					continue
				}
			}
			i = markupText(&x, l, i, &m)
		}
	}
	x.emit(len(s), Text)
	return mkState(inner.mode(), m, 0, inner.aux()), x.toks
}

func markupText(x *lx, l *langDef, i int, m *uint16) int {
	s := x.s
	j := i
	for j < len(s) && s[j] != '<' && s[j] != '&' && !(s[j] == '{' && l.conf&mkInterp != 0 && hasAt(s, j, "{{")) {
		j++
	}
	x.emit(j, Text)
	if j >= len(s) {
		return j
	}
	switch s[j] {
	case '&':
		k := j + 1
		for k < len(s) && k < j+32 && (isWord(s[k]) || s[k] == '#') {
			k++
		}
		if k < len(s) && s[k] == ';' && k > j+1 {
			x.emit(k+1, NameEntity)
			return k + 1
		}
		x.emit(j+1, Text)
		return j + 1
	case '{':
		k := indexAt(s, j+2, "}}")
		if k < 0 {
			k = len(s)
		}
		x.emit(j+2, Punctuation)
		_, x.toks = scanNested(&langs[l.embed], State{}, s[j+2:k], x.toks, j+2)
		x.end = k
		k = min(k+2, len(s))
		x.emit(k, Punctuation)
		return k
	}
	switch {
	case hasAt(s, j, "<!--"):
		*m = mkComment
		x.emit(j+4, Comment)
		return j + 4
	case hasAt(s, j, "<![CDATA["):
		*m = mkCDATA
		x.emit(j+9, CommentPreproc)
		return j + 9
	case hasAt(s, j, "<!") || hasAt(s, j, "<?"):
		*m = mkDecl
		x.emit(j+2, CommentPreproc)
		return j + 2
	}
	k := j + 1
	if k < len(s) && s[k] == '/' {
		k++
	}
	e := k
	for e < len(s) && (isWord(s[e]) || s[e] == '-' || s[e] == ':' || s[e] == '.') {
		e++
	}
	if e == k {
		x.emit(j+1, Text)
		return j + 1
	}
	x.emit(k, Punctuation)
	if s[k] == '.' {
		x.emit(e, NameFunction)
	} else {
		x.emit(e, NameTag)
	}
	*m = mkTag
	if k == j+1 && l.conf&mkEmbed != 0 {
		switch name := s[k:e]; {
		case len(name) == 6 && hasFold(name, "script"):
			*m |= mkScriptTag
		case len(name) == 5 && hasFold(name, "style"):
			*m |= mkStyleTag
		}
	}
	return e
}

func markupTag(x *lx, i int, m *uint16) int {
	s := x.s
	b := s[i]
	switch {
	case isSpace(b):
		j := skipSpace(s, i)
		x.emit(j, Text)
		return j
	case b == '>' || (b == '/' && i+1 < len(s) && s[i+1] == '>'):
		j := i + 1
		if b == '/' {
			j++
		}
		x.emit(j, Punctuation)
		switch {
		case b == '/':
			*m = mkText
		case *m&mkScriptTag != 0:
			*m = mkScript
		case *m&mkStyleTag != 0:
			*m = mkStyle
		default:
			*m = mkText
		}
		return j
	case b == '=':
		x.emit(i+1, Operator)
		return i + 1
	case b == '"' || b == '\'':
		x.emit(i+1, String)
		if b == '"' {
			*m = *m&^0xF | mkDQ
		} else {
			*m = *m&^0xF | mkSQ
		}
		return i + 1
	}
	j := i
	for j < len(s) && !isSpace(s[j]) && s[j] != '=' && s[j] != '>' && s[j] != '"' && s[j] != '\'' && !(s[j] == '/' && j+1 < len(s) && s[j+1] == '>') {
		j++
	}
	if j == i {
		j++
	}
	cls := NameAttribute
	if i > 0 && s[i-1] == '=' {
		cls = String
	}
	x.emit(j, cls)
	return j
}

func indexAt(s string, i int, sub string) int {
	for j := i; j+len(sub) <= len(s); j++ {
		if s[j] == sub[0] && s[j:j+len(sub)] == sub {
			return j
		}
	}
	return -1
}

func indexByteAt(s string, i int, b byte) int {
	for j := i; j < len(s); j++ {
		if s[j] == b {
			return j
		}
	}
	return -1
}

func indexFold(s string, i int, sub string) int {
	for j := i; j+len(sub) <= len(s); j++ {
		if s[j] == '<' && hasFold(s[j:j+len(sub)], sub) {
			return j
		}
	}
	return -1
}

func hasFold(s, lower string) bool {
	if len(s) < len(lower) {
		return false
	}
	for k := 0; k < len(lower); k++ {
		b := s[k]
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		if b != lower[k] {
			return false
		}
	}
	return true
}

func tmplIn(t *tmplSpec, s string, i, end int) (int, int) {
	if end < 0 {
		end = len(s)
	}
	for j := i; j < end; j++ {
		if t.first[s[j]] {
			if k := t.at(s, j); k >= 0 {
				return k, j
			}
		}
	}
	return -1, 0
}

func indexAnyAt(s string, i int) int {
	for j := i; j < len(s); j++ {
		if s[j] == '<' || s[j] == '&' {
			return j + 1
		}
	}
	return -1
}
