package glint

const (
	rstNormal = iota
	rstLiteralNext
	rstLiteral
	rstComment
	rstDirective
	rstCode
	rstAfterAdorn
)

func scanRST(l *langDef, st State, s string, toks []Token) (State, []Token) {
	x := lx{s: s, toks: toks}
	mode := st.outer()
	blank := skipSpace(s, 0) == len(s)
	indented := len(s) > 0 && isSpace(s[0])
	if blank || indented {
		switch mode {
		case rstLiteralNext, rstLiteral:
			x.emit(len(s), String)
			if !blank {
				mode = rstLiteral
			}
			return mkState(0, mode, 0, 0), x.toks
		case rstComment:
			x.emit(len(s), Comment)
			return st, x.toks
		case rstDirective:
			i := skipSpace(s, 0)
			if i < len(s) && s[i] == ':' {
				if k := indexByteAt(s, i+1, ':'); k > i+1 {
					x.emit(i+1, Punctuation)
					x.emit(k, NameConstant)
					x.emit(k+1, Punctuation)
					i = k + 1
				}
			}
			rstInline(&x, i)
			return st, x.toks
		case rstCode:
			if blank {
				x.emit(len(s), Text)
				return st, x.toks
			}
			i := skipSpace(s, 0)
			x.emit(i, Text)
			inner, sub := scanNested(&langs[st.sub()], mkState(st.mode(), 0, 0, st.aux()), s[i:], x.toks, i)
			return mkState(inner.mode(), rstCode, st.sub(), inner.aux()), sub
		}
	}
	i := skipSpace(s, 0)
	switch {
	case blank:
		x.emit(len(s), Text)
		return State{}, x.toks
	case rstAdornment(s):
		x.emit(len(s), GenericHeading)
		return mkState(0, rstAfterAdorn, 0, 0), x.toks
	case mode == rstAfterAdorn:
		x.emit(len(s), GenericHeading)
		return State{}, x.toks
	case hasAt(s, i, ".. "):
		x.emit(i+2, Punctuation)
		j := skipSpace(s, i+2)
		switch {
		case j < len(s) && s[j] == '_':
			k := indexByteAt(s, j, ':')
			if k < 0 {
				k = len(s)
			}
			x.emit(k, NameTag)
			rstInline(&x, k)
			return State{}, x.toks
		case j < len(s) && (s[j] == '[' || s[j] == '|'):
			k := indexByteAt(s, j+1, s[j]+2*boolInt(s[j] == '['))
			if k < 0 {
				k = len(s) - 1
			}
			x.emit(k+1, NameConstant)
			j = skipSpace(s, k+1)
		}
		k := j
		for k < len(s) && (isWord(s[k]) || s[k] == '-' || s[k] == ':' && !hasAt(s, k, "::")) {
			k++
		}
		if !hasAt(s, k, "::") {
			x.emit(len(s), Comment)
			return mkState(0, rstComment, 0, 0), x.toks
		}
		name := s[j:k]
		x.emit(k, NameFunction)
		x.emit(k+2, Punctuation)
		x.emit(len(s), Text)
		if name == "code" || name == "code-block" || name == "sourcecode" {
			arg := s[skipSpace(s, k+2):]
			for len(arg) > 0 && isSpace(arg[len(arg)-1]) {
				arg = arg[:len(arg)-1]
			}
			if lg := ByName(arg); lg != 0 {
				return mkState(0, rstCode, lg, 0), x.toks
			}
		}
		return mkState(0, rstDirective, 0, 0), x.toks
	case i+1 < len(s) && (s[i] == '-' || s[i] == '*' || s[i] == '+') && s[i+1] == ' ':
		x.emit(i+1, Keyword)
		i++
	case i < len(s) && s[i] == ':' && i+1 < len(s) && isAlpha(s[i+1]):
		if k := indexByteAt(s, i+1, ':'); k > 0 && (k+1 == len(s) || s[k+1] == ' ') {
			x.emit(i+1, Punctuation)
			x.emit(k, NameConstant)
			x.emit(k+1, Punctuation)
			i = k + 1
		}
	default:
		if k := rstEnum(s, i); k > i {
			x.emit(k, Keyword)
			i = k
		}
	}
	rstInline(&x, i)
	if len(s) >= 2 && s[len(s)-2:] == "::" {
		return mkState(0, rstLiteralNext, 0, 0), x.toks
	}
	return State{}, x.toks
}

func boolInt(b bool) byte {
	if b {
		return 1
	}
	return 0
}

func rstAdornment(s string) bool {
	e := len(s)
	for e > 0 && isSpace(s[e-1]) {
		e--
	}
	if e < 3 {
		return false
	}
	c := s[0]
	if isWord(c) || isSpace(c) {
		return false
	}
	for k := 1; k < e; k++ {
		if s[k] != c {
			return false
		}
	}
	return true
}

func rstEnum(s string, i int) int {
	j := i
	if hasAt(s, j, "#.") {
		j += 2
	} else {
		for j < len(s) && isDigit(s[j]) {
			j++
		}
		if j == i || j >= len(s) || (s[j] != '.' && s[j] != ')') {
			return i
		}
		j++
	}
	if j < len(s) && s[j] != ' ' {
		return i
	}
	return j
}

func rstInline(x *lx, i int) {
	s := x.s
	for i < len(s) {
		b := s[i]
		start := i == 0 || !isWord(s[i-1])
		switch {
		case b == '`' && hasAt(s, i, "``"):
			if k := indexAt(s, i+2, "``"); k >= 0 {
				x.emit(i, Text)
				x.emit(k+2, String)
				i = k + 2
				continue
			}
		case b == '`':
			if k := indexByteAt(s, i+1, '`'); k > 0 {
				x.emit(i, Text)
				e := k + 1
				cls := String
				for e < len(s) && s[e] == '_' {
					e++
					cls = NameTag
				}
				x.emit(e, cls)
				i = e
				continue
			}
		case b == '*' && start:
			n := 1
			if hasAt(s, i, "**") {
				n = 2
			}
			if k := indexAt(s, i+n, s[i:i+n]); k > i+n {
				x.emit(i, Text)
				cls := GenericEmph
				if n == 2 {
					cls = GenericStrong
				}
				x.emit(k+n, cls)
				i = k + n
				continue
			}
		case b == ':' && start && i+1 < len(s) && isAlpha(s[i+1]):
			k := i + 1
			for k < len(s) && (isWord(s[k]) || s[k] == '-' || s[k] == ':' && k+1 < len(s) && s[k+1] != '`') {
				k++
			}
			if hasAt(s, k, ":`") {
				x.emit(i, Text)
				x.emit(k+1, NameFunction)
				i = k + 1
				continue
			}
		case b == '|' && start:
			if k := indexByteAt(s, i+1, '|'); k > i+1 {
				x.emit(i, Text)
				e := k + 1
				for e < len(s) && s[e] == '_' {
					e++
				}
				x.emit(e, NameTag)
				i = e
				continue
			}
		case b == 'h' && (hasAt(s, i, "https://") || hasAt(s, i, "http://")):
			k := i
			for k < len(s) && !isSpace(s[k]) && s[k] != '>' && s[k] != '`' {
				k++
			}
			x.emit(i, Text)
			x.emit(k, String)
			i = k
			continue
		}
		i++
	}
	x.emit(len(s), Text)
}

const (
	adocNormal = iota
	adocListing
	adocComment
	adocLiteral
)

func scanAsciidoc(l *langDef, st State, s string, toks []Token) (State, []Token) {
	x := lx{s: s, toks: toks}
	mode := st.mode()
	switch mode {
	case adocListing, adocLiteral:
		x.emit(len(s), String)
		if (mode == adocListing && adocFence(s, '-')) || (mode == adocLiteral && adocFence(s, '.')) {
			return State{}, x.toks
		}
		return st, x.toks
	case adocComment:
		x.emit(len(s), Comment)
		if adocFence(s, '/') {
			return State{}, x.toks
		}
		return st, x.toks
	}
	switch {
	case s == "":
		return State{}, toks
	case adocFence(s, '-'):
		x.emit(len(s), String)
		return st.withModeAux(adocListing, 0), x.toks
	case adocFence(s, '.'):
		x.emit(len(s), String)
		return st.withModeAux(adocLiteral, 0), x.toks
	case adocFence(s, '/'):
		x.emit(len(s), Comment)
		return st.withModeAux(adocComment, 0), x.toks
	case hasAt(s, 0, "//"):
		x.emit(len(s), CommentSingle)
		return State{}, x.toks
	case s[0] == '=' || (s[0] == '#' && len(s) > 1 && (s[1] == ' ' || s[1] == '#')):
		x.emit(len(s), GenericHeading)
		return State{}, x.toks
	case s[0] == '[' && s[len(s)-1] == ']':
		x.emit(len(s), CommentPreproc)
		return State{}, x.toks
	case s[0] == ':' && len(s) > 1:
		if k := indexByteAt(s, 1, ':'); k > 0 {
			x.emit(k+1, NameAttribute)
			rstInline(&x, k+1)
			return State{}, x.toks
		}
	}
	i := 0
	if k := skipSpace(s, 0); k < len(s) && (s[k] == '*' || s[k] == '.' || s[k] == '-') {
		e := k
		for e < len(s) && s[e] == s[k] {
			e++
		}
		if e < len(s) && s[e] == ' ' {
			x.emit(e, Keyword)
			i = e
		}
	}
	adocInline(&x, i)
	return State{}, x.toks
}

func adocFence(s string, c byte) bool {
	e := len(s)
	for e > 0 && isSpace(s[e-1]) {
		e--
	}
	if e < 4 {
		return false
	}
	for k := 0; k < e; k++ {
		if s[k] != c {
			return false
		}
	}
	return true
}

func adocInline(x *lx, i int) {
	s := x.s
	for i < len(s) {
		b := s[i]
		start := i == 0 || !isWord(s[i-1])
		switch {
		case (b == '`' || b == '*' || b == '_') && start:
			if k := indexByteAt(s, i+1, b); k > i+1 && (k+1 == len(s) || !isWord(s[k+1])) {
				x.emit(i, Text)
				cls := String
				switch b {
				case '*':
					cls = GenericStrong
				case '_':
					cls = GenericEmph
				}
				x.emit(k+1, cls)
				i = k + 1
				continue
			}
		case b == '{':
			if k := indexByteAt(s, i+1, '}'); k > i+1 {
				x.emit(i, Text)
				x.emit(k+1, NameVariable)
				i = k + 1
				continue
			}
		case b == 'h' && (hasAt(s, i, "https://") || hasAt(s, i, "http://")) || b == 'l' && hasAt(s, i, "link:"):
			k := i
			for k < len(s) && !isSpace(s[k]) && s[k] != '[' {
				k++
			}
			x.emit(i, Text)
			x.emit(k, NameTag)
			i = k
			continue
		}
		i++
	}
	x.emit(len(s), Text)
}
