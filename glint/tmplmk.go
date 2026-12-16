package glint

type tmplDelim struct {
	open, close string
	marks       string
	lang        Lang
	code        *langDef
	cls         Class
	eol         bool
}

func (d *tmplDelim) def() *langDef {
	if d.code != nil {
		return d.code
	}
	if d.lang != 0 {
		return &langs[d.lang]
	}
	return nil
}

type tmplSpec struct {
	delims []tmplDelim
	brace  Lang
	blocks bool
	front  Lang
	first  [256]bool
}

const (
	mkTmpl  = 9
	mkFront = 10
)

const tmplBrace = 15

func (t *tmplSpec) init() {
	for _, d := range t.delims {
		t.first[d.open[0]] = true
	}
	if t.brace != 0 {
		t.first['{'] = true
	}
}

func (t *tmplSpec) at(s string, i int) int {
	if !t.first[s[i]] {
		return -1
	}
	for k, d := range t.delims {
		if hasAt(s, i, d.open) && (!d.eol || i == skipSpace(s, 0)) {
			return k
		}
	}
	if t.brace != 0 && s[i] == '{' {
		return tmplBrace
	}
	return -1
}

func tmplRet(m uint16) uint16 {
	switch m & 0xF {
	case mkTag:
		return 1
	case mkDQ:
		return 2
	case mkSQ:
		return 3
	}
	return 0
}

func tmplBack(m uint16) uint16 {
	flags := m & (mkScriptTag | mkStyleTag)
	switch m >> 6 & 3 {
	case 1:
		return mkTag | flags
	case 2:
		return mkDQ | flags
	case 3:
		return mkSQ | flags
	}
	return mkText
}

func tmplRun(x *lx, t *tmplSpec, inner *State, i int, m *uint16, k int, resume bool) int {
	s := x.s
	if !resume {
		*m = mkTmpl | tmplRet(*m)<<6 | uint16(k)<<8 | *m&(mkScriptTag|mkStyleTag)
		*inner = State{}
	}
	if k == tmplBrace {
		return tmplBraceRun(x, t, inner, i, m, resume)
	}
	d := &t.delims[k]
	if d.eol {
		x.emit(len(s), d.cls)
		*m = tmplBack(*m)
		return len(s)
	}
	def := d.def()
	a := i
	if !resume {
		a = i + len(d.open)
		for a < len(s) && indexByteAt(d.marks, 0, s[a]) >= 0 {
			a++
		}
		if def != nil {
			x.emit(a, d.cls)
		}
	}
	j := indexAt(s, a, d.close)
	if def == nil {
		if j < 0 {
			x.emit(len(s), d.cls)
			return len(s)
		}
		x.emit(j+len(d.close), d.cls)
		*m = tmplBack(*m)
		return j + len(d.close)
	}
	end := j
	if j < 0 {
		end = len(s)
	} else {
		for end > a && indexByteAt(d.marks, 0, s[end-1]) >= 0 {
			end--
		}
	}
	*inner, x.toks = scanNested(def, *inner, s[a:end], x.toks, a)
	x.end = end
	if j < 0 {
		return len(s)
	}
	x.emit(j+len(d.close), d.cls)
	*inner = State{}
	*m = tmplBack(*m)
	return j + len(d.close)
}

func tmplBraceRun(x *lx, t *tmplSpec, inner *State, i int, m *uint16, resume bool) int {
	s := x.s
	a := i
	depth := int(*m >> 12)
	if !resume {
		depth = 0
		a = i + 1
		x.emit(a, Punctuation)
		if t.blocks && a < len(s) && (s[a] == '#' || s[a] == ':' || s[a] == '/' || s[a] == '@') {
			e := a + 1
			for e < len(s) && isWord(s[e]) {
				e++
			}
			x.emit(e, Keyword)
			a = e
		}
	}
	j := a
	for ; j < len(s); j++ {
		switch b := s[j]; b {
		case '{':
			depth++
		case '}':
			if depth == 0 {
				goto done
			}
			depth--
		case '"', '\'', '`':
			if e := indexByteAt(s, j+1, b); e > 0 {
				j = e
			}
		}
	}
done:
	*inner, x.toks = scanNested(&langs[t.brace], *inner, s[a:j], x.toks, a)
	x.end = j
	if j >= len(s) {
		*m = *m&0x0FFF | uint16(min(depth, 15))<<12
		return len(s)
	}
	x.emit(j+1, Punctuation)
	*inner = State{}
	*m = tmplBack(*m)
	return j + 1
}

func tmplFront(x *lx, t *tmplSpec, inner *State, m *uint16) {
	s := x.s
	if isFence(s) {
		x.emit(len(s), Punctuation)
		*m, *inner = mkText, State{}
		return
	}
	*inner, x.toks = scanNested(&langs[t.front], *inner, s, x.toks, 0)
	x.end = len(s)
}

func isFence(s string) bool {
	for len(s) > 0 && (s[len(s)-1] == ' ' || s[len(s)-1] == '\r') {
		s = s[:len(s)-1]
	}
	return s == "---"
}
