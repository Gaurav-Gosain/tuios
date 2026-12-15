package glint

// The shell scanner reads bash, zsh, fish and other shells.

type shellSpec struct {
	fish bool
	ps   bool // PowerShell: $var, -op words, # and <# #> comments
	kw   []kwGroup
	lazy lazyKw
}

var bashSpec = shellSpec{kw: []kwGroup{
	{c: Keyword, words: "if then else elif fi case esac for select while until do done in time coproc"},
	{c: Keyword, words: "function", role: roleFunc},
	{c: Keyword, words: "export local declare readonly typeset unset", role: roleType},
	{c: NameBuiltin, words: "alias bg bind break builtin caller cd command compgen complete compopt continue dirs disown echo enable eval exec exit false fc fg getopts hash help history jobs kill let logout mapfile popd printf pushd pwd read readarray return set shift shopt source suspend test times trap true type ulimit umask unalias wait autoload emulate setopt unsetopt zle zmodload bindkey"},
}}

var fishSpec = shellSpec{fish: true, kw: []kwGroup{
	{c: Keyword, words: "begin end if else switch case for in while return break continue and or not"},
	{c: Keyword, words: "function", role: roleFunc},
	{c: NameBuiltin, words: "abbr alias argparse bg bind block builtin cd command commandline complete contains count dirh dirs disown echo emit eval exec exit false fg fish_add_path functions history jobs math nextd open popd prevd printf pushd pwd random read realpath set set_color source status string test time true type ulimit wait"},
}}

const (
	shCode = iota
	shDQ
	shSQ
	shHeredoc // aux: delimiter hash; bit 4 indent, bit 5 raw
	shANSI
	shBack
	shCont = 1 << 8 // the line before ended with a backslash in code
)

type shx struct {
	lx
	sp    *shellSpec
	kw    *kwTable
	cmd   bool // the next word is in command position
	role  uint8
	mode  uint16
	aux   uint32
	hd    uint32
	hdf   uint16
	hdSet bool
	depth int
}

func scanShell(l *langDef, st State, s string, toks []Token) (State, []Token) {
	return scanShellSpec(l.shell, st, s, toks, 0)
}

func scanShellSpec(sp *shellSpec, st State, s string, toks []Token, base int) (State, []Token) {
	x := shx{lx: lx{s: s, toks: toks, base: base}, sp: sp, kw: sp.lazy.get(sp.kw, false), cmd: st.mode()&shCont == 0, mode: st.mode() &^ shCont, aux: st.aux()}
	i := 0
	switch x.mode & 0xF {
	case shDQ:
		i = x.dq(0)
	case shSQ:
		i = x.sq(0)
	case shANSI:
		i = x.ansi(0)
	case shBack:
		i = x.back(0)
	case shHeredoc:
		i = x.heredocLine()
	default:
		x.mode = shCode
	}
	if i == 0 && st.mode() == 0 && hasAt(s, 0, "#!") {
		x.emit(len(s), CommentHashbang)
		i = len(s)
	}
	i = x.code(i, 0)
	x.emit(len(s), Text)
	if x.mode == shCode {
		if x.hdSet {
			x.mode, x.aux = shHeredoc|x.hdf, x.hd
		} else {
			x.aux = 0
			if len(s) > 0 && s[len(s)-1] == '\\' {
				x.mode = shCont
			}
		}
	}
	return mkState(x.mode, 0, 0, x.aux), x.toks
}

func isShellMeta(b byte) bool {
	switch b {
	case ' ', '\t', '\r', '|', '&', ';', '<', '>', '(', ')', '$', '`', '"', '\'', '\\', '{', '}':
		return true
	}
	return false
}

// code scans shell code from i. With stop set, it returns at an unmatched
// stop byte, for a command substitution.
func (x *shx) code(i int, stop byte) int {
	s := x.s
	depth := 0
	for i < len(s) {
		b := s[i]
		switch {
		case isSpace(b):
			j := skipSpace(s, i)
			x.emitHot(j, Text)
			i = j
		case b == '#' && (i == 0 || isSpace(s[i-1]) || s[i-1] == ';' || s[i-1] == '('):
			if x.sp.ps && hasAt(s, i, "#>") {
				x.emitHot(i+2, CommentMultiline)
				i += 2
				continue
			}
			x.emitHot(len(s), CommentSingle)
			return len(s)
		case b == '"':
			x.emitHot(i+1, StringDouble)
			i = x.dq(i + 1)
			x.cmd = false
		case b == '\'':
			x.emitHot(i+1, StringSingle)
			i = x.sq(i + 1)
			x.cmd = false
		case b == '`':
			x.emitHot(i+1, StringBacktick)
			i = x.back(i + 1)
		case b == '$':
			i = x.dollar(i, false)
			x.cmd = false
		case b == '\\':
			if i+1 == len(s) {
				x.emitHot(i+1, Text)
				i++
				continue
			}
			e := min(i+2, len(s))
			x.emitHot(e, StringEscape)
			i = e
		case b == '<' && hasAt(s, i, "<<") && !hasAt(s, i, "<<<") && !x.sp.fish:
			if j := x.heredocOpen(i); j > i {
				i = j
				continue
			}
			x.emitHot(i+2, Operator)
			i += 2
		case b == '(' && x.sp.fish:
			x.emitHot(i+1, Punctuation)
			x.cmd = true
			i++
			if stop != 0 {
				depth++
			}
		case b == ')' || b == '}':
			if stop != 0 && depth == 0 && b == stop {
				return i
			}
			if depth > 0 {
				depth--
			}
			x.emitHot(i+1, Punctuation)
			x.cmd = b == '}'
			i++
		case b == '(' || b == '{':
			if stop != 0 {
				depth++
			}
			x.emitHot(i+1, Punctuation)
			x.cmd = true
			i++
		case b == ';' || b == '|' || b == '&':
			j := i + 1
			for j < len(s) && (s[j] == ';' || s[j] == '|' || s[j] == '&') {
				j++
			}
			x.emitHot(j, Operator)
			x.cmd = true
			x.role = 0
			i = j
		case b == '<' || b == '>':
			j := i + 1
			for j < len(s) && (s[j] == '<' || s[j] == '>' || s[j] == '&' || s[j] == '|' || s[j] == '=') {
				j++
			}
			x.emitHot(j, Operator)
			i = j
		default:
			i = x.word(i)
		}
	}
	return i
}

func (x *shx) word(i int) int {
	s := x.s
	j := i
	for j < len(s) && !isShellMeta(s[j]) {
		if s[j] == '=' && x.cmd && j > i {
			break
		}
		j++
	}
	if j == i {
		x.emitHot(i+1, Text)
		return i + 1
	}
	w := s[i:j]
	role := x.role
	x.role = 0
	if x.cmd && j < len(s) && s[j] == '=' && validName(w) {
		x.emitHot(j, varClass(w))
		x.emitHot(j+1, Operator)
		k := j + 1
		for k < len(s) && !isShellMeta(s[k]) {
			k++
		}
		x.emitHot(k, String)
		return k
	}
	if role == roleType {
		x.role = roleType
		x.emitHot(j, varClass(w))
		return j
	}
	if role == roleFunc {
		x.emitHot(j, NameFunction)
		x.cmd = false
		return j
	}
	if x.cmd {
		if e, ok := x.kw.find(w); ok {
			x.emitHot(j, e.c)
			x.role = e.role
			if e.c == NameBuiltin {
				x.cmd = false
			} else if e.role == roleType {
				x.cmd = true
			} else {
				switch w {
				case "for", "select", "case", "in", "function", "set":
					x.cmd = false
				}
			}
			return j
		}
		k := skipSpace(s, j)
		if hasAt(s, k, "()") {
			x.emitHot(j, NameFunction)
			x.cmd = false
			return j
		}
		if x.sp.ps && w[0] == '-' {
			x.emitHot(j, OperatorWord)
			return j
		}
		x.cmd = false
		if w == "[" || w == "[[" || w == "]" || w == "]]" {
			x.emitHot(j, Punctuation)
			return j
		}
		x.emitHot(j, NameFunction)
		return j
	}
	if allDigits(w) {
		x.emitHot(j, NumberInteger)
		return j
	}
	if x.sp.ps && w[0] == '-' && len(w) > 1 && isAlpha(w[1]) {
		x.emitHot(j, OperatorWord)
		return j
	}
	if x.sp.fish && (w == "end" || w == "else" || w == "and" || w == "or" || w == "not") && i == skipSpace(s, 0) {
		x.emitHot(j, Keyword)
		return j
	}
	x.emitHot(j, Text)
	return j
}

// varClass is the class of a variable name: ALL_CAPS names read as
// constants.
func varClass(w string) Class {
	if allCaps(w) || (len(w) == 1 && isUpper(w[0])) {
		return NameConstant
	}
	return NameVariable
}

func validName(w string) bool {
	if w == "" || isDigit(w[0]) {
		return false
	}
	for i := 0; i < len(w); i++ {
		if !isWord(w[i]) && w[i] != '[' && w[i] != ']' && w[i] != '+' {
			return false
		}
	}
	return true
}

func allDigits(w string) bool {
	for i := 0; i < len(w); i++ {
		if !isDigit(w[i]) {
			return false
		}
	}
	return w != ""
}

// dollar reads a $ expansion at i. In a string, a command substitution
// that the line does not close ends at the line end.
func (x *shx) dollar(i int, inStr bool) int {
	s := x.s
	j := i + 1
	if j >= len(s) {
		x.emit(j, Text)
		return j
	}
	switch b := s[j]; {
	case b == '{':
		return x.braceVar(i)
	case b == '(':
		if hasAt(s, j, "((") {
			x.emit(j+2, Punctuation)
			return x.sub(j+2, inStr)
		}
		x.emit(j+1, Punctuation)
		return x.sub(j+1, inStr)
	case b == '\'' && !inStr:
		x.emit(j+1, StringSingle)
		return x.ansi(j + 1)
	case isWord(b):
		x.emit(j, Punctuation)
		k := j
		if isDigit(b) {
			x.emit(j+1, NumberInteger)
			return j + 1
		}
		for k < len(s) && isWord(s[k]) {
			k++
		}
		x.emit(k, varClass(s[j:k]))
		return k
	case b == '@' || b == '*' || b == '#' || b == '?' || b == '$' || b == '!' || b == '-':
		x.emit(j, Punctuation)
		x.emit(j+1, NameVariable)
		return j + 1
	}
	x.emit(j, Text)
	return j
}

// braceVar reads a ${...} expansion at i.
func (x *shx) braceVar(i int) int {
	s := x.s
	x.emit(i+2, Punctuation)
	j := i + 2
	if j < len(s) && (s[j] == '!' || s[j] == '#') {
		x.emit(j+1, Operator)
		j++
	}
	k := j
	for k < len(s) && isWord(s[k]) {
		k++
	}
	x.emit(k, varClass(s[j:k]))
	depth := 0
	for k < len(s) {
		b := s[k]
		switch {
		case b == '}':
			if depth == 0 {
				x.emit(k+1, Punctuation)
				return k + 1
			}
			depth--
			x.emit(k+1, Punctuation)
			k++
		case b == '$':
			if k+1 < len(s) && s[k+1] == '{' {
				depth++
			}
			k = x.dollar(k, true)
		case b == '"' || b == '\'':
			k = quoted(&x.lx, k, b, String)
		case isWord(b):
			e := k
			for e < len(s) && isWord(s[e]) {
				e++
			}
			x.emit(e, Text)
			k = e
		default:
			x.emit(k+1, Operator)
			k++
		}
	}
	return k
}

// sub reads the body of a command substitution from i to its ).
func (x *shx) sub(i int, inStr bool) int {
	if x.depth >= 8 {
		return i
	}
	x.depth++
	cmd, role, mode := x.cmd, x.role, x.mode
	x.cmd, x.mode = true, shCode
	j := x.code(i, ')')
	if x.mode != shCode && inStr {
		x.mode = mode
	}
	if x.mode == shCode {
		x.mode = mode
	}
	x.cmd, x.role = cmd, role
	x.depth--
	if j < len(x.s) && x.s[j] == ')' {
		k := j + 1
		if hasAt(x.s, k, ")") && k > 1 && x.s[k-2] != '(' {
			k++
		}
		x.emit(k, Punctuation)
		return k
	}
	return j
}

func (x *shx) dq(i int) int {
	s := x.s
	for j := i; j < len(s); {
		switch s[j] {
		case '"':
			x.emit(j+1, StringDouble)
			x.mode = shCode
			return j + 1
		case '\\':
			x.emit(j, StringDouble)
			e := min(j+2, len(s))
			x.emit(e, StringEscape)
			j = e
			continue
		case '$':
			if j+1 < len(s) && (isWord(s[j+1]) || s[j+1] == '{' || s[j+1] == '(' || s[j+1] == '@' || s[j+1] == '?') {
				x.emit(j, StringDouble)
				j = x.dollar(j, true)
				continue
			}
		case '`':
			x.emit(j, StringDouble)
			x.emit(j+1, StringBacktick)
			mode := x.mode
			j = x.back(j + 1)
			if x.mode == shBack {
				x.mode = mode
			}
			continue
		}
		if x.sp.fish && s[j] == '(' {
			// fish expands no command in quotes.
		}
		j++
	}
	x.emit(len(s), StringDouble)
	x.mode = shDQ
	return len(s)
}

func (x *shx) sq(i int) int {
	s := x.s
	for j := i; j < len(s); j++ {
		if s[j] == '\'' {
			x.emit(j+1, StringSingle)
			x.mode = shCode
			return j + 1
		}
		if x.sp.fish && s[j] == '\\' {
			j++
		}
	}
	x.emit(len(s), StringSingle)
	x.mode = shSQ
	return len(s)
}

func (x *shx) ansi(i int) int {
	s := x.s
	for j := i; j < len(s); j++ {
		if s[j] == '\\' {
			x.emit(j, StringSingle)
			e := min(j+2, len(s))
			x.emit(e, StringEscape)
			j = e - 1
			continue
		}
		if s[j] == '\'' {
			x.emit(j+1, StringSingle)
			x.mode = shCode
			return j + 1
		}
	}
	x.emit(len(s), StringSingle)
	x.mode = shANSI
	return len(s)
}

func (x *shx) back(i int) int {
	s := x.s
	for j := i; j < len(s); j++ {
		if s[j] == '\\' {
			j++
			continue
		}
		if s[j] == '`' {
			x.emit(j+1, StringBacktick)
			x.mode = shCode
			return j + 1
		}
	}
	x.emit(len(s), StringBacktick)
	x.mode = shBack
	return len(s)
}

func (x *shx) heredocOpen(i int) int {
	s := x.s
	j := i + 2
	f := uint16(0)
	if j < len(s) && s[j] == '-' {
		f |= 1 << 4
		j++
	}
	j = skipSpace(s, j)
	q := byte(0)
	if j < len(s) && (s[j] == '\'' || s[j] == '"') {
		q = s[j]
		j++
		f |= 1 << 5
	}
	if j < len(s) && s[j] == '\\' {
		j++
		f |= 1 << 5
	}
	k := j
	for k < len(s) && (isWord(s[k]) || s[k] == '-' || s[k] == '.') {
		k++
	}
	if k == j {
		return i
	}
	e := k
	if q != 0 {
		if e >= len(s) || s[e] != q {
			return i
		}
		e++
	}
	x.emit(e, StringHeredoc)
	x.hd, x.hdf, x.hdSet = hashWord(s[j:k], false), shHeredoc|f, true
	return e
}

func (x *shx) heredocLine() int {
	s := x.s
	i := 0
	if x.mode&(1<<4) != 0 {
		for i < len(s) && s[i] == '\t' {
			i++
		}
	}
	e := len(s)
	for e > i && (s[e-1] == '\r' || s[e-1] == ' ') {
		e--
	}
	if e > i && hashWord(s[i:e], false) == x.aux {
		x.emit(len(s), StringHeredoc)
		x.mode, x.aux = shCode, 0
		return len(s)
	}
	if x.mode&(1<<5) == 0 {
		for j := 0; j < len(s); j++ {
			if s[j] == '$' && j+1 < len(s) && (isWord(s[j+1]) || s[j+1] == '{' || s[j+1] == '(') {
				x.emit(j, StringHeredoc)
				mode := x.mode
				j = x.dollar(j, true) - 1
				x.mode = mode
			}
		}
	}
	x.emit(len(s), StringHeredoc)
	return len(s)
}
