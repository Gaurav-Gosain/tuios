package glint

import "strings"

type shellSpec struct {
	fish bool
	ps   bool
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
	shHeredoc
	shANSI
	shBack
	shLast
	shPair
	shTriple
	shNested
	shCont = 1 << 8
)

type shx struct {
	lx
	sp    *shellSpec
	kw    *kwTable
	cmd   bool
	role  uint8
	mode  uint16
	hd    State
	start int
	depth int
}

func scanShell(l *langDef, st State, s string, toks []Token) (State, []Token) {
	sp := l.shell
	x := shx{lx: lx{s: s, toks: toks}, sp: sp, kw: sp.lazy.get(sp.kw, false), cmd: st.mode()&shCont == 0, mode: st.mode() &^ shCont}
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
	case shHeredoc, shLast, shPair, shTriple, shNested:
		out := x.heredocLine(st)
		return out, x.toks
	default:
		x.mode = shCode
	}
	if st == (State{}) && len(s) > 0 && s[0] == '#' && !sp.ps {
		c := CommentSingle
		if len(s) > 1 && s[1] == '!' {
			c = CommentHashbang
		}
		return State{}, append(toks, tok(len(s), c))
	}
	x.code(i, 0, false)
	x.emit(len(s), Text)
	if x.mode == shCode {
		if x.hd != (State{}) {
			return x.hd, x.toks
		}
		if len(s) > 0 && s[len(s)-1] == '\\' {
			x.mode = shCont
		}
	}
	return mkState(x.mode, 0, 0, 0), x.toks
}

var shellMeta = [256]bool{
	' ': true, '\t': true, '\r': true, '|': true, '&': true, ';': true, '<': true, '>': true, '(': true, ')': true,
	'$': true, '`': true, '"': true, '\'': true, '\\': true, '{': true, '}': true,
}

func (x *shx) code(i int, stop byte, arithmetic bool) int {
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
			e := escEnd(s, i)
			x.emitHot(e, StringEscape)
			i = e
		case b == '<' && !arithmetic && hasAt(s, i, "<<") && !hasAt(s, i, "<<<") && !x.sp.fish:
			if j := x.heredocOpen(i); j > i {
				i = j
				continue
			}
			x.emitHot(i+2, Operator)
			i += 2
		case b == '(' && x.cmd && !arithmetic && x.sp == &bashSpec && hasAt(s, i, "(("):
			x.emitHot(i+2, Punctuation)
			i = x.sub(i+2, false, true)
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
			x.start = j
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
	for j < len(s) && !shellMeta[s[j]] {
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
		for k < len(s) && !shellMeta[s[k]] {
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
	if (w == "-c" || w == "-e") && x.sp == &bashSpec {
		if end := x.script(i, j); end > j {
			return end
		}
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
			return x.sub(j+2, inStr, true)
		}
		x.emit(j+1, Punctuation)
		return x.sub(j+1, inStr, false)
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

func (x *shx) sub(i int, inStr, arithmetic bool) int {
	if x.depth >= 8 {
		return i
	}
	x.depth++
	cmd, role, mode, start := x.cmd, x.role, x.mode, x.start
	x.start = i
	x.cmd, x.mode = true, shCode
	j := x.code(i, ')', arithmetic)
	if x.mode != shCode && inStr {
		x.mode = mode
	}
	if x.mode == shCode {
		x.mode = mode
	}
	x.cmd, x.role, x.start = cmd, role, start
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
			e := escEnd(s, j)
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
			e := escEnd(s, j)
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
		f |= shTabs
		j++
	}
	j = skipSpace(s, j)
	q := byte(0)
	if j < len(s) && (s[j] == '\'' || s[j] == '"') {
		q = s[j]
		j++
		f |= shLiteral
	}
	if q == 0 && j < len(s) && s[j] == '\\' {
		j++
		f |= shLiteral
	}
	k := j
	if q != 0 {
		for k < len(s) && s[k] != q {
			k++
		}
		if k == len(s) {
			return i
		}
	} else {
		for k < len(s) && (isWord(s[k]) || s[k] == '-' || s[k] == '.') {
			k++
		}
		if k == j {
			return i
		}
	}
	e := k
	if q != 0 {
		e++
	}
	x.emit(e, StringHeredoc)
	if x.hd.v&15 == shTriple {
		return e
	}
	lang := shellLanguage(s[x.start:], 0)
	if lang == 0 {
		lang = ByName(s[j:k])
	}
	if lang == 0 {
		lang = shUnknown
	}
	doc := mkState(shHeredoc|f|uint16(lang)<<6, 0, 0, markerHash(s[j:k]))
	switch x.hd.v & 15 {
	case 0:
		x.hd = doc
	case shHeredoc:
		x.hd = State{shPair | compactDoc(x.hd)<<4 | compactDoc(doc)<<24}
	case shPair:
		x.hd = State{x.hd.v&^15 | shTriple | compactDoc(doc)<<44}
	}
	return e
}

// Only inspect the command when a heredoc or a quoted script needs it.
// A redirect can occur on either side of <<, up to the next pipe.
func shellLanguage(s string, flag byte) Lang {
	var prog, wrapper string
	var lang Lang
	skip, file, dockerBuild, dockerFile := false, false, false, false
	for i := 0; i < len(s); {
		i = skipSpace(s, i)
		if i >= len(s) || strings.IndexByte("|;&()#", s[i]) >= 0 {
			break
		}
		if s[i] == '<' || s[i] == '>' {
			file = s[i] == '>'
			skip = !file
			i++
			for i < len(s) && (s[i] == '<' || s[i] == '>' || s[i] == '-') {
				i++
			}
			continue
		}
		start := i
		for i < len(s) && !isSpace(s[i]) && strings.IndexByte("|;&()<>", s[i]) < 0 {
			switch s[i] {
			case '\'', '"':
				if end := strings.IndexByte(s[i+1:], s[i]); end >= 0 {
					i += end + 1
				}
			case '\\':
				if i+1 < len(s) {
					i++
				}
			}
			i++
		}
		w := strings.Trim(s[start:i], "'\"")
		if skip {
			skip = false
			continue
		}
		if file || prog == "tee" && !strings.HasPrefix(w, "-") {
			file = false
			if l := Detect(w, ""); l != 0 {
				return l
			}
			continue
		}
		if prog != "" {
			if prog == "docker" {
				if dockerFile && w == "-" && dockerBuild {
					lang = langDocker
				}
				dockerFile = hasWord("-f --file", w)
				dockerBuild = dockerBuild || w == "build"
			}
			continue
		}
		if strings.HasPrefix(w, "-") {
			skip = hasWord("-u -g -h -C -p --user --group -o -F -J --adjustment --signal --kill-after", w) ||
				wrapper == "timeout" && (w == "-s" || w == "-k") ||
				wrapper == "nice" && w == "-n" || wrapper == "ssh" && (w == "-i" || w == "-l")
			continue
		}
		if strings.Contains(w, "=") {
			continue
		}
		if hasWord("timeout ssh", wrapper) {
			wrapper = ""
			continue
		}
		w, _, _ = strings.Cut(w, " ")
		w = w[strings.LastIndexByte(w, '/')+1:]
		switch {
		case hasWord("env sudo timeout nice ssh", w):
			wrapper = w
			continue
		case hasWord("psql sqlite3 mysql", w):
			lang = langSQL
		case w == "jq":
			lang = langJSON
		default:
			lang = byProgram(w)
		}
		prog = w
		if flag != 0 {
			break
		}
	}
	switch flag {
	case 'c':
		if lang != langBash && lang != langZsh && lang != langPython {
			return 0
		}
	case 'e':
		if lang != langJavaScript && lang != langRuby && lang != langPerl {
			return 0
		}
	}
	return lang
}

func (x *shx) script(flag, end int) int {
	s := x.s
	i := skipSpace(s, end)
	if i >= len(s) || (s[i] != '\'' && s[i] != '"') {
		return end
	}
	lang := shellLanguage(s[x.start:flag], s[flag+1])
	if lang == 0 {
		return end
	}
	j := strings.IndexByte(s[i+1:], s[i])
	if j < 0 {
		return end
	}
	j += i + 1
	cls := StringSingle
	if s[i] == '"' {
		if strings.ContainsAny(s[i+1:j], "\\$`") {
			return end
		}
		cls = StringDouble
	}
	x.emit(i, Text)
	x.emit(i+1, cls)
	_, x.toks = scanNested(&langs[lang], State{}, s[i+1:j], x.toks, i+1)
	x.end = j
	x.emit(j+1, cls)
	x.cmd = false
	return j + 1
}

const (
	shDocBits       = (1<<20 - 1) << 4
	shBodyBits      = (1<<20 - 1) << 44
	shTabs          = 1 << 4
	shLiteral       = 1 << 5
	shUnknown  Lang = 255 // Only the first body line can supply a shebang.
)

// One document uses the regular mode and 24-bit marker hash. For a queue,
// the four low bits count down from shTriple to shLast. Each document takes
// 20 bits: two flags, a language byte and ten bits of the hash. With two
// documents the last slot holds the active scanner mode instead.
func compactDoc(st State) uint64 {
	return st.v>>4&1023 | uint64(st.aux()&1023)<<10
}

func markerHash(s string) uint32 {
	h := uint32(2166136261)
	for i := 0; i < len(s); i++ {
		h = (h ^ uint32(s[i])) * 16777619
	}
	return h & auxMask
}

func (x *shx) heredocLine(st State) State {
	kind := st.v & 15
	mode := st.mode()
	mask, hash := uint32(auxMask), st.aux()
	inner := mkState(st.outer(), 0, 0, uint32(st.sub()))
	if kind != shHeredoc {
		mask, hash = 1023, uint32(st.v>>14)&1023
		inner = State{st.v >> 44}
		if kind == shTriple {
			inner = State{}
		}
		if kind == shNested {
			inner = State{shLast | st.v>>20&shDocBits | st.v&shBodyBits}
		}
	}
	line := strings.TrimSuffix(x.s, "\r")
	if mode&shTabs != 0 {
		line = strings.TrimLeft(line, "\t")
	}
	if markerHash(line)&mask == hash {
		x.emit(len(x.s), StringHeredoc)
		switch kind {
		case shPair:
			return State{shLast | st.v>>20&shDocBits}
		case shTriple:
			return State{shPair | st.v>>24<<4}
		}
		return State{}
	}
	l := Lang(mode >> 6)
	if l == shUnknown {
		l = 0
		if strings.HasPrefix(line, "#!") {
			l = byShebang(line[2:])
		}
		st.v = st.v&^(255<<6) | uint64(l)<<6
	}
	if l != 0 {
		inner, x.toks = l.Line(inner, x.s, x.toks)
	} else {
		x.emit(len(x.s), StringHeredoc)
	}
	if mode&shLiteral == 0 && strings.IndexByte(x.s, '$') >= 0 {
		x.expand()
	}
	if kind == shTriple {
		return st
	}
	if kind == shHeredoc && inner.v&15 == shHeredoc && langs[l].shell != nil {
		return State{shNested | compactDoc(st)<<4 | compactDoc(inner)<<24}
	}
	if kind == shHeredoc {
		return mkState(st.mode(), inner.mode(), Lang(inner.aux()), hash)
	}
	if kind == shNested {
		if inner == (State{}) {
			return State{shLast | st.v&shDocBits}
		}
		return State{shNested | st.v&shDocBits | inner.v&shDocBits<<20 | inner.v&shBodyBits}
	}
	return State{st.v&^shBodyBits | uint64(inner.mode())<<44}
}

// Scan the full body line first so a substitution inside a string doesn't
// change its closing quote. Merge the shell tokens in the caller's buffer.
func (x *shx) expand() {
	body := x.toks
	x.toks = append(x.toks, tok(0, 255))
	n := len(x.toks)
	x.end = 0
	for j := 0; j+1 < len(x.s); j++ {
		if x.s[j] == '\\' {
			j++
			continue
		}
		if x.s[j] != '$' {
			continue
		}
		b := x.s[j+1]
		if !isWord(b) && b != '{' && b != '(' {
			continue
		}
		for len(body) > 0 && body[0].End() <= j {
			x.emit(body[0].End(), body[0].Class())
			body = body[1:]
		}
		if len(body) > 0 {
			x.emit(j, body[0].Class())
		}
		j = x.dollar(j, true) - 1
	}
	for _, t := range body {
		x.emit(t.End(), t.Class())
	}
	x.toks = x.toks[:copy(x.toks, x.toks[n:])]
}
