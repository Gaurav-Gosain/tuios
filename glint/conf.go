package glint

// The config scanner reads data formats: JSON, YAML, TOML, INI and kin.

const (
	confJSON = iota + 1
	confYAML
	confTOML
	confINI
	confProps
)

func scanConf(l *langDef, st State, s string, toks []Token) (State, []Token) {
	x := lx{s: s, toks: toks}
	switch l.conf {
	case confJSON:
		st = scanJSON(&x, st)
	case confYAML:
		st = scanYAML(&x, st)
	case confTOML:
		st = scanTOML(&x, st)
	case confINI, confProps:
		st = scanINI(&x, st, l.conf == confProps)
	}
	x.emit(len(s), Text)
	return st, x.toks
}

// JSON, with the comments of JSONC.

func scanJSON(x *lx, st State) State {
	s := x.s
	i := 0
	if st.mode() == 1 {
		i = blockEnd(x, 0, "*/", CommentMultiline)
		if i < 0 {
			return st
		}
	}
	for i < len(s) {
		b := s[i]
		switch {
		case isSpace(b):
			j := skipSpace(s, i)
			x.emitHot(j, Text)
			i = j
		case b == '"' || b == '\'':
			j := quoted(x, i, b, StringDouble)
			if k := skipSpace(s, j); k < len(s) && s[k] == ':' {
				retag(x, i, NameTag)
			}
			i = j
		case hasAt(s, i, "//"):
			x.emitHot(len(s), CommentSingle)
			return State{}
		case hasAt(s, i, "/*"):
			i = blockEnd(x, i+2, "*/", CommentMultiline)
			if i < 0 {
				return mkState(1, 0, 0, 0)
			}
		case isDigit(b) || (b == '-' && i+1 < len(s) && isDigit(s[i+1])):
			j := i
			if b == '-' {
				j++
			}
			j, cls := scanNumber(s, j)
			x.emitHot(j, cls)
			i = j
		case isAlpha(b):
			j := i
			for j < len(s) && isWord(s[j]) {
				j++
			}
			switch s[i:j] {
			case "true", "false", "null", "NaN", "Infinity":
				x.emitHot(j, KeywordConstant)
			default:
				if k := skipSpace(s, j); k < len(s) && s[k] == ':' {
					x.emitHot(j, NameTag)
				} else {
					x.emitHot(j, Text)
				}
			}
			i = j
		default:
			x.emitHot(i+1, Punctuation)
			i++
		}
	}
	return State{}
}

// retag gives class c to the last token, which starts at i.
func retag(x *lx, i int, c Class) {
	n := len(x.toks)
	if n == 0 {
		return
	}
	start := x.base
	if n > 1 {
		start = x.toks[n-2].End()
	}
	if start != i+x.base {
		// The token merged into an earlier one: split it.
		end := x.toks[n-1].End()
		x.toks[n-1] = tok(i+x.base, x.toks[n-1].Class())
		x.toks = append(x.toks, tok(end, c))
		return
	}
	x.toks[n-1] = tok(x.toks[n-1].End(), c)
}

// quoted reads a string at i that closes with q, with backslash escapes.
func quoted(x *lx, i int, q byte, c Class) int {
	s := x.s
	for j := i + 1; j < len(s); j++ {
		if s[j] == '\\' {
			j++
			continue
		}
		if s[j] == q {
			x.emit(j+1, c)
			return j + 1
		}
	}
	x.emit(len(s), c)
	return len(s)
}

// blockEnd reads a comment to its close from i. It returns -1 when the line
// ends first.
func blockEnd(x *lx, i int, close string, c Class) int {
	s := x.s
	for j := i; j+len(close) <= len(s); j++ {
		if hasAt(s, j, close) {
			x.emit(j+len(close), c)
			return j + len(close)
		}
	}
	x.emit(len(s), c)
	return -1
}

// YAML.

// YAML keeps its own state in outer: bit 0 marks a block scalar, the
// bits above hold the indent of its parent. sub is the language of the
// block, and mode and aux hold that language's state.
const (
	yBlock = 1
)

// yamlEmbed returns the language of the value of key: a GitHub Actions
// run step is shell.
func yamlEmbed(key string) Lang {
	if key == "run" {
		return langBash
	}
	return 0
}

func indentOf(s string) int {
	i := 0
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return i
}

func scanYAML(x *lx, st State) State {
	s := x.s
	ind := indentOf(s)
	if st.outer()&yBlock != 0 {
		if ind == len(s) || ind > int(st.outer()>>1) {
			if st.sub() != 0 && int(st.sub()) < len(langs) {
				in := mkState(st.mode(), 0, 0, st.aux())
				def := &langs[st.sub()]
				out, toks := scanNested(def, in, s, x.toks, x.base)
				x.toks, x.end = toks, len(s)
				st = st.withModeAux(out.mode(), out.aux())
				return st
			}
			x.emit(len(s), String)
			return st
		}
		st = State{}
	}
	i := ind
	x.emit(i, Text)
	if i == 0 && (hasAt(s, 0, "---") || hasAt(s, 0, "...")) && (len(s) == 3 || isSpace(s[3])) {
		x.emit(3, Punctuation)
		i = 3
	}
	if i < len(s) && s[i] == '%' && i == 0 {
		x.emit(len(s), CommentPreproc)
		return State{}
	}
	for i < len(s) && s[i] == '-' && (i+1 == len(s) || s[i+1] == ' ') {
		x.emit(i+1, Punctuation)
		i = skipSpace(s, i+1)
		x.emit(i, Text)
	}
	// A key.
	var embed Lang
	if k := yamlKey(s, i); k > i {
		embed = yamlEmbed(s[i:k])
		x.emit(k, NameTag)
		x.emit(k+1, Punctuation)
		i = k + 1
	} else if hasAt(s, i, "? ") {
		x.emit(i+1, Punctuation)
		i++
	}
	if embed != 0 {
		j := skipSpace(s, i)
		if j < len(s) && s[j] != '|' && s[j] != '>' && s[j] != '"' && s[j] != '\'' && s[j] != '#' {
			x.emit(j, Text)
			def := &langs[embed]
			_, toks := scanNested(def, State{}, s[j:], x.toks, x.base+j)
			x.toks, x.end = toks, len(s)
			return State{}
		}
	}
	st = yamlValue(x, i, ind)
	if st.outer()&yBlock != 0 {
		st = st.withSub(embed)
	}
	return st
}

// scanNested scans s, which starts at base in the line, with the language
// def, inside another language's region.
func scanNested(def *langDef, st State, s string, toks []Token, base int) (State, []Token) {
	// The nested scanner starts on an empty slice, so it never merges its
	// first token into the outer scanner's last one, whose end is not in s.
	n := len(toks)
	var out State
	var sub []Token
	if def.nested != nil {
		out, sub = def.nested(def, st, s, toks[n:])
	} else {
		out, sub = def.scan(def, st, s, toks[n:])
	}
	for k := range sub {
		sub[k] = tok(sub[k].End()+base, sub[k].Class())
	}
	return mkState(out.mode(), 0, 0, out.aux()), append(toks[:n], sub...)
}

// yamlKey returns the end of a key at i, before its colon, or i.
func yamlKey(s string, i int) int {
	if i >= len(s) {
		return i
	}
	b := s[i]
	if b == '"' || b == '\'' {
		j := i + 1
		for j < len(s) && s[j] != b {
			if s[j] == '\\' && b == '"' {
				j++
			}
			j++
		}
		if j < len(s) {
			j++
			if j < len(s) && s[j] == ':' && (j+1 == len(s) || s[j+1] == ' ') {
				return j
			}
		}
		return i
	}
	if b == '#' || b == '[' || b == '{' || b == '&' || b == '*' || b == '!' || b == '|' || b == '>' {
		return i
	}
	for j := i; j < len(s); j++ {
		if s[j] == ':' && (j+1 == len(s) || s[j+1] == ' ' || s[j+1] == '\t') {
			return j
		}
		if s[j] == '#' && j > i && s[j-1] == ' ' {
			return i
		}
	}
	return i
}

func yamlValue(x *lx, i, ind int) State {
	s := x.s
	flow := 0
	for i < len(s) {
		b := s[i]
		switch {
		case isSpace(b):
			j := skipSpace(s, i)
			x.emit(j, Text)
			i = j
		case b == '#' && (i == 0 || isSpace(s[i-1])):
			x.emit(len(s), CommentSingle)
			return State{}
		case b == '"':
			i = quoted(x, i, '"', StringDouble)
		case b == '\'':
			j := i + 1
			for j < len(s) {
				if s[j] == '\'' {
					if j+1 < len(s) && s[j+1] == '\'' {
						j += 2
						continue
					}
					break
				}
				j++
			}
			x.emit(min(j+1, len(s)), StringSingle)
			i = min(j+1, len(s))
		case b == '&' || b == '*':
			j := i + 1
			for j < len(s) && !isSpace(s[j]) && s[j] != ',' && s[j] != ']' && s[j] != '}' {
				j++
			}
			x.emit(j, NameLabel)
			i = j
		case b == '!':
			j := i + 1
			for j < len(s) && !isSpace(s[j]) {
				j++
			}
			x.emit(j, KeywordType)
			i = j
		case (b == '|' || b == '>') && flow == 0:
			j := i + 1
			for j < len(s) && (s[j] == '-' || s[j] == '+' || isDigit(s[j])) {
				j++
			}
			x.emit(j, Punctuation)
			k := skipSpace(s, j)
			if k == len(s) || s[k] == '#' {
				x.emit(k, Text)
				if k < len(s) {
					x.emit(len(s), CommentSingle)
				}
				return mkState(0, uint16(yBlock|min(ind, 0x7FFF)<<1), 0, 0)
			}
			i = j
		case b == '[' || b == '{':
			flow++
			x.emit(i+1, Punctuation)
			i++
		case b == ']' || b == '}':
			flow--
			x.emit(i+1, Punctuation)
			i++
		case b == ',' && flow > 0:
			x.emit(i+1, Punctuation)
			i++
		default:
			if flow > 0 {
				if k := yamlKey(s, i); k > i {
					x.emit(k, NameTag)
					x.emit(k+1, Punctuation)
					i = k + 1
					continue
				}
			}
			j := i
			for j < len(s) && !(s[j] == '#' && isSpace(s[j-1])) && !(flow > 0 && (s[j] == ',' || s[j] == ']' || s[j] == '}')) {
				j++
			}
			e := j
			for e > i && isSpace(s[e-1]) {
				e--
			}
			x.emit(e, yamlScalar(s[i:e]))
			i = e
		}
	}
	return State{}
}

func yamlScalar(v string) Class {
	switch v {
	case "true", "false", "True", "False", "TRUE", "FALSE", "yes", "no", "Yes", "No", "on", "off", "null", "Null", "NULL", "~":
		return KeywordConstant
	}
	if v != "" && (isDigit(v[0]) || ((v[0] == '-' || v[0] == '+' || v[0] == '.') && len(v) > 1 && isDigit(v[1]))) {
		j := 0
		if v[0] == '-' || v[0] == '+' {
			j = 1
		}
		if e, cls := scanNumber(v, j); e == len(v) {
			return cls
		}
	}
	return Literal
}

// TOML.

const (
	tStr3  = 1 // in """; aux 0, or ''' with aux 1
	tArray = 2 // in an array; aux: its depth
)

func scanTOML(x *lx, st State) State {
	s := x.s
	i := 0
	if st.mode() == tStr3 {
		q := "\"\"\""
		if st.aux() == 1 {
			q = "'''"
		}
		j := strEnd3(s, 0, q, st.aux() == 0)
		if j < 0 {
			x.emitHot(len(s), String)
			return st
		}
		x.emitHot(j, String)
		i = j
	}
	i = skipSpace(s, i)
	x.emitHot(i, Text)
	arr := 0
	if st.mode() == tArray {
		arr = int(st.aux())
	}
	key := arr == 0
	if i < len(s) && s[i] == '[' && arr == 0 && st.mode() == 0 {
		for i < len(s) && s[i] == '[' {
			i++
		}
		x.emitHot(i, Punctuation)
		for i < len(s) && s[i] != ']' && s[i] != '#' {
			j := i
			if s[i] == '"' || s[i] == '\'' {
				j = quoted(x, i, s[i], NameTag)
			} else {
				for j < len(s) && s[j] != '.' && s[j] != ']' && s[j] != '#' && s[j] != '"' {
					j++
				}
				x.emitHot(j, NameTag)
			}
			if j < len(s) && s[j] == '.' {
				x.emitHot(j+1, Punctuation)
				j++
			}
			i = j
		}
		for i < len(s) && s[i] == ']' {
			i++
		}
		x.emitHot(i, Punctuation)
		key = false
	}
	for i < len(s) {
		b := s[i]
		switch {
		case isSpace(b):
			j := skipSpace(s, i)
			x.emitHot(j, Text)
			i = j
		case b == '#':
			x.emitHot(len(s), CommentSingle)
			i = len(s)
		case b == '=':
			x.emitHot(i+1, Operator)
			key = false
			i++
		case b == '"' || b == '\'':
			if hasAt(s, i, "\"\"\"") || hasAt(s, i, "'''") {
				q := s[i : i+3]
				j := strEnd3(s, i+3, q, b == '"')
				if j < 0 {
					x.emitHot(len(s), String)
					aux := uint32(0)
					if b == '\'' {
						aux = 1
					}
					return mkState(tStr3, 0, 0, aux)
				}
				x.emitHot(j, String)
				i = j
				continue
			}
			c := StringDouble
			if b == '\'' {
				c = StringSingle
			}
			i = quoted(x, i, b, c)
		case key && (isWord(b) || b == '-'):
			j := i
			for j < len(s) && (isWord(s[j]) || s[j] == '-') {
				j++
			}
			x.emitHot(j, NameAttribute)
			i = j
		case isDigit(b) || ((b == '-' || b == '+') && i+1 < len(s) && isDigit(s[i+1])):
			j := i
			for j < len(s) && (isWord(s[j]) || s[j] == '-' || s[j] == ':' || s[j] == '.' || s[j] == '+') {
				j++
			}
			v := s[i:j]
			if len(v) >= 10 && v[4] == '-' && isDigit(v[0]) || len(v) >= 8 && v[2] == ':' {
				x.emitHot(j, LiteralDate)
			} else {
				k := i
				if b == '-' || b == '+' {
					k++
				}
				e, cls := scanNumber(s, k)
				if e < j {
					e, cls = j, Number
				}
				x.emitHot(e, cls)
				j = e
			}
			i = j
		case isAlpha(b):
			j := i
			for j < len(s) && isWord(s[j]) {
				j++
			}
			switch s[i:j] {
			case "true", "false":
				x.emitHot(j, KeywordConstant)
			case "inf", "nan":
				x.emitHot(j, NumberFloat)
			default:
				x.emitHot(j, Text)
			}
			i = j
		case b == '{':
			key = true
			x.emitHot(i+1, Punctuation)
			i++
		case b == ',':
			x.emitHot(i+1, Punctuation)
			i++
			if depthBrace(s[:i]) {
				key = true
			}
		case b == '[':
			arr++
			x.emitHot(i+1, Punctuation)
			i++
		case b == ']':
			if arr > 0 {
				arr--
			}
			x.emitHot(i+1, Punctuation)
			i++
		default:
			x.emitHot(i+1, Punctuation)
			i++
		}
	}
	if arr > 0 {
		return mkState(tArray, 0, 0, uint32(min(arr, 255)))
	}
	return State{}
}

// depthBrace reports whether s has an open { that no } closes.
func depthBrace(s string) bool {
	d := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '{':
			d++
		case '}':
			d--
		case '[':
			if d == 0 {
				return false
			}
		}
	}
	return d > 0
}

// strEnd3 returns the index after the close q, or -1.
func strEnd3(s string, i int, q string, esc bool) int {
	for j := i; j+len(q) <= len(s); j++ {
		if esc && s[j] == '\\' {
			j++
			continue
		}
		if hasAt(s, j, q) {
			j += len(q)
			for j < len(s) && s[j] == q[0] {
				j++
			}
			return j
		}
	}
	return -1
}

// INI, systemd units, properties and .env files.

func scanINI(x *lx, st State, props bool) State {
	s := x.s
	i := skipSpace(s, 0)
	x.emit(i, Text)
	if i >= len(s) {
		return State{}
	}
	switch s[i] {
	case '#', ';':
		if s[i] == ';' && props {
			break
		}
		x.emit(len(s), CommentSingle)
		return State{}
	case '!':
		if props {
			x.emit(len(s), CommentSingle)
			return State{}
		}
	case '[':
		if !props && st.mode() == 0 {
			x.emit(len(s), Keyword)
			return State{}
		}
	}
	if st.mode() == 1 {
		x.emit(len(s), String)
		if s[len(s)-1] == '\\' {
			return st
		}
		return State{}
	}
	j := i
	for j < len(s) && s[j] != '=' && !(props && s[j] == ':') {
		j++
	}
	if j == len(s) {
		x.emit(len(s), Text)
		return State{}
	}
	e := j
	for e > i && isSpace(s[e-1]) {
		e--
	}
	if hasAt(s, i, "export ") {
		x.emit(i+6, Keyword)
	}
	x.emit(e, NameAttribute)
	x.emit(j, Text)
	x.emit(j+1, Operator)
	k := skipSpace(s, j+1)
	x.emit(k, Text)
	if k < len(s) {
		v := s[k:]
		switch {
		case v[0] == '"' || v[0] == '\'':
			quoted(x, k, v[0], String)
		case v == "true" || v == "false" || v == "yes" || v == "no" || v == "on" || v == "off":
			x.emit(len(s), KeywordConstant)
		default:
			if e, cls := scanNumber(s, k); isDigit(v[0]) && e == len(s) {
				x.emit(e, cls)
			} else {
				x.emit(len(s), String)
			}
		}
	}
	if s[len(s)-1] == '\\' {
		return mkState(1, 0, 0, 0)
	}
	return State{}
}
