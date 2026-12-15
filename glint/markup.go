package glint

// The markup scanner reads HTML, XML and Vue. Script and style elements
// embed JavaScript and CSS. The markup mode is kept in the outer part of
// the state, and an embedded scanner's state in the mode and aux parts.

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

// The markup flags, in langDef.conf.
const (
	mkEmbed  = 1 << iota // script and style elements embed code
	mkInterp             // {{ }} holds an expression (Vue)
)

const mkScriptTag = 1 << 4 // in mkTag: the open tag is a script element
const mkStyleTag = 1 << 5  // in mkTag: the open tag is a style element

func scanMarkup(l *langDef, st State, s string, toks []Token) (State, []Token) {
	x := lx{s: s, toks: toks}
	m := st.outer()
	inner := mkState(st.mode(), 0, 0, st.aux())
	i := 0
	for i < len(s) {
		switch m & 0xF {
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
			if j < 0 {
				x.emit(len(s), String)
				return mkState(0, m, 0, 0), x.toks
			}
			i = j + 1
			x.emit(i, String)
			m = mkTag | m&^0xF
		case mkTag:
			i = markupTag(&x, i, &m)
		default:
			i = markupText(&x, l, i, &m)
		}
	}
	x.emit(len(s), Text)
	return mkState(inner.mode(), m, 0, inner.aux()), x.toks
}

// markupText scans text up to a tag, a comment or an entity.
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
	x.emit(e, NameTag)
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

// markupTag scans the attributes of an open tag, up to its >.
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

// indexFold is indexAt for an ASCII sub, ignoring case.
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
