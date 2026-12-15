package glint

import (
	"math/bits"
	"sync/atomic"
)

// The code scanner reads the C family and most other programming languages.
// A codeSpec gives each language's comments, strings, words and quirks.

const (
	fCall           uint64 = 1 << iota // a name before ( is a function
	fCapsType                          // a name that starts upper case is a type
	fCapsConst                         // an ALL_CAPS name is a constant
	fPreproc                           // # first on a line starts a directive
	fDecorator                         // @name is a decorator
	fAtVar                             // @name is an instance variable
	fDollarVar                         // $name is a variable
	fRegex                             // /re/ where a value may start
	fRustAttr                          // #[...] is an attribute
	fLifetime                          // 'a with no closing quote is a label
	fMacroBang                         // name! is a macro
	fSymbol                            // :name is a symbol
	fHeredoc                           // <<ID, <<~ID, <<-ID heredocs
	fPHPHeredoc                        // <<<ID heredocs
	fCharLit                           // 'x' is a character
	fLuaLong                           // [[ ]] strings and --[[ ]] comments
	fCppRaw                            // R"d( )d" raw strings
	fRustRaw                           // r#" "# raw strings
	fSwiftRaw                          // #" "# raw strings
	fRubyDoc                           // =begin and =end
	fKeySym                            // name: is a symbol (Ruby, Elixir)
	fCapsCall                          // fCall only for names that start lower case
	fDollarCall                        // $ starts a name (JavaScript)
	fJSX                               // <Tag> where a value may start
	fPercentLit                        // %w( ) and friends (Ruby)
	fPerlQuote                         // q( ) qq( ) qw( ) m// s/// (Perl)
	fTypeAfterColon                    // the name after : is a type
	fNoCallSpace                       // fCall needs ( right after the name
	fGoTypes                           // Go: names in type positions are types
	fCmtFirst                          // a line comment opens only first on a line (Vim)
	fBackslashCmd                      // \\name is a command (TeX)
	fCmdFirst                          // a name first on a line is a function (a command)
	fLispCall                          // a name right after ( is a function
	fLowerConst                        // a lower case name that is not a call is a constant (Erlang atoms)
)

const (
	sRaw         uint8 = 1 << iota // no escapes
	sMulti                         // may span lines
	sDouble                        // a doubled closer is an escaped closer
	sDollar                        // ${...} and $name interpolation
	sHash                          // #{...} interpolation
	sParen                         // \(...) interpolation
	sBrace                         // {...} interpolation, {{ is an escape
	sDollarBrace                   // ${...} only
)

type blockPair struct {
	open, close string
	nest        bool
	cls         Class
}

type strKind struct {
	open, close string
	cls         Class
	flags       uint8
}

type codeSpec struct {
	flags    uint64
	line     []string // line comment openers
	lineCls  Class    // class of a line comment, CommentSingle if 0
	block    []blockPair
	strs     []strKind
	prefixes string // words that may prefix a string, such as "r b f rb"
	kw       []kwGroup
	ci       bool
	extra    string // identifier bytes besides letters, digits and _
	startX   string // identifier start bytes besides letters and _
	ops      string // operator bytes; the default set when empty
	punct    string // punctuation bytes; the default set when empty
	lineStr  string // a marker that starts a string to the end of the line
	memberKw string // keywords that stay keywords after a dot, such as Rust's await
	sigils   []sigil

	lazy lazyKw
	kwt  atomic.Pointer[kwTable]
	// The byte tables live on the heap from first use, so a language
	// that is never scanned costs only its spec in the binary.
	*codeTab
}

// sigil is a byte that makes the name after it one token of cls. With
// first, only at the start of a line.
type sigil struct {
	b     byte
	cls   Class
	first bool
}

// codeTab holds the byte tables setup builds from a codeSpec.
type codeTab struct {
	act   [256]uint8
	act0  [256]uint8 // the action of a special byte with no special meaning
	idc   [256]bool  // identifier bytes after the first
	affix [256]bool  // bytes after a name that make it a string prefix
	// slowAfter: bytes after a name that need step: string prefixes, extra
	// identifier bytes, a macro ! or a symbol :
	slowAfter  [256]bool
	lineFirst  [256]bool // first bytes of line comment openers
	blockFirst [256]bool
	strFirst   [256]bool
	nameFlags  uint64 // the flags name needs
}

const (
	aOther uint8 = iota
	aSpace
	aIdent
	aDigit
	aOp
	aPunct
	aSpecial
)

const (
	mCode     = 0
	mStr      = 1 << 12 // low 6 bits: kind, bits 6-7: prefix flags
	mBlock    = 2 << 12 // bits 8-11: pair, low 8 bits: depth
	mHeredoc  = 3 << 12 // aux: delimiter hash; bit 0 indent, bit 1 raw, bit 2 php
	mHashRaw  = 4 << 12 // aux: hash count; bit 0 swift
	mLuaStr   = 5 << 12 // aux: level
	mLuaCmt   = 6 << 12 // aux: level
	mCppRaw   = 7 << 12 // aux: delimiter hash
	mRubyDoc  = 8 << 12
	mJSX      = 9 << 12 // bit 11: in a tag, low bits: open elements
	mTypeMask = 0xF << 12
)

// prefix flags kept in a string mode
const (
	pRaw    = 1 << 6
	pInterp = 2 << 6
)

func (sp *codeSpec) table() *kwTable {
	sp.lazy.once.Do(func() {
		sp.setup()
		sp.lazy.t = buildKw(sp.kw, sp.ci)
		sp.kwt.Store(sp.lazy.t)
	})
	return sp.lazy.t
}

func (sp *codeSpec) setup() {
	sp.codeTab = new(codeTab)
	ops := sp.ops
	if ops == "" {
		ops = "+-*/%=&|^!<>~?"
	}
	punct := sp.punct
	if punct == "" {
		punct = "()[]{},;.:"
	}
	for i := 0; i < len(ops); i++ {
		sp.act[ops[i]] = aOp
	}
	for i := 0; i < len(punct); i++ {
		sp.act[punct[i]] = aPunct
	}
	for c := 0; c < 256; c++ {
		b := byte(c)
		switch {
		case isSpace(b):
			sp.act[c] = aSpace
		case isDigit(b):
			sp.act[c] = aDigit
		case isAlpha(b) || b == '_' || b >= 0x80:
			sp.act[c] = aIdent
		}
	}
	for i := 0; i < len(sp.startX); i++ {
		sp.act[sp.startX[i]] = aIdent
	}
	for c := 0; c < 256; c++ {
		sp.idc[c] = isWord(byte(c))
	}
	for i := 0; i < len(sp.extra); i++ {
		sp.idc[sp.extra[i]] = true
	}
	sp.act0 = sp.act
	if sp.prefixes != "" {
		sp.affix['"'], sp.affix['\''], sp.affix['#'] = true, true, true
	}
	sp.nameFlags = sp.flags & (fGoTypes | fMacroBang | fKeySym | fCall | fCapsConst | fCapsType | fCapsCall | fCmdFirst | fLispCall | fLowerConst)
	sp.slowAfter = sp.affix
	if sp.lineCls == Text {
		sp.lineCls = CommentSingle
	}
	for _, m := range sp.line {
		sp.lineFirst[m[0]] = true
	}
	for _, bp := range sp.block {
		sp.blockFirst[bp.open[0]] = true
	}
	for _, k := range sp.strs {
		sp.strFirst[k.open[0]] = true
	}
	for i := 0; i < len(sp.extra); i++ {
		sp.slowAfter[sp.extra[i]] = true
	}
	if sp.flags&fMacroBang != 0 {
		sp.slowAfter['!'] = true
	}
	if sp.flags&fKeySym != 0 {
		sp.slowAfter[':'] = true
	}
	special := func(c byte) {
		if sp.act[c] != aIdent {
			sp.act[c] = aSpecial
		}
	}
	for _, m := range sp.line {
		special(m[0])
	}
	for _, b := range sp.block {
		special(b.open[0])
	}
	for _, k := range sp.strs {
		special(k.open[0])
	}
	if sp.lineStr != "" {
		special(sp.lineStr[0])
	}
	for _, sg := range sp.sigils {
		special(sg.b)
	}
	special('#')
	special('\'')
	if sp.flags&(fDecorator|fAtVar) != 0 {
		special('@')
	}
	if sp.flags&fDollarVar != 0 {
		special('$')
	}
	if sp.flags&(fRegex|fPerlQuote) != 0 {
		special('/')
	}
	if sp.flags&(fSymbol|fTypeAfterColon) != 0 {
		special(':')
	}
	if sp.flags&(fHeredoc|fPHPHeredoc|fJSX) != 0 {
		special('<')
	}
	if sp.flags&fLuaLong != 0 {
		special('[')
		special('-')
	}
	if sp.flags&fPercentLit != 0 {
		special('%')
	}
	if sp.flags&fBackslashCmd != 0 {
		special('\\')
	}
}

func (sp *codeSpec) isIdent(c byte) bool { return sp.idc[c] }

// cs is one line scan of the code scanner.
type cs struct {
	lx
	sp     *codeSpec
	kw     *kwTable
	mode   uint16
	aux    uint32
	val    bool  // the last token ends a value, so / divides
	role   uint8 // role of the last keyword, for the next name
	depth  int   // recursion depth of interpolation
	depth0 int   // bracket depth inside the innermost interpolation
	hd     uint32
	hdf    uint16
	hdSet  bool
	tnext  bool // fGoTypes: the next name is in a type position
	pname  int  // fGoTypes: end of the last plain name, plus one
	pclose int  // fGoTypes: end of the last ), plus one
	sig    int8 // fGoTypes: 1 when the line holds a signature, -1 when not
}

func scanCode(l *langDef, st State, s string, toks []Token) (State, []Token) {
	return scanCodeSpec(l.code, st, s, toks, 0)
}

func scanCodeSpec(sp *codeSpec, st State, s string, toks []Token, base int) (State, []Token) {
	kw := sp.kwt.Load()
	if kw == nil {
		kw = sp.table()
	}
	c := cs{lx: lx{s: s, toks: toks, base: base}, sp: sp, kw: kw}
	i := 0
	if m := st.mode(); m != mCode {
		c.mode, c.aux = m, st.aux()
		i = c.resume()
	} else if len(s) > 1 && s[0] == '#' && s[1] == '!' && !hasAt(s, 0, "#![") {
		c.emit(len(s), CommentHashbang)
		i = len(s)
	} else if sp.flags&fRubyDoc != 0 && hasAt(s, 0, "=begin") {
		c.emit(len(s), CommentMultiline)
		c.mode, i = mRubyDoc, len(s)
	}
	if i < len(s) {
		c.code(i, 0)
	}
	c.emit(len(s), Text)
	if c.hdSet && c.mode == mCode {
		c.mode, c.aux = mHeredoc|c.hdf, c.hd
	}
	if c.mode == mCode {
		return st.withModeAux(0, 0), c.toks
	}
	return st.withModeAux(c.mode, c.aux), c.toks
}

// resume continues the construct open at the start of the line and
// returns where code starts again.
func (c *cs) resume() int {
	s := c.s
	switch c.mode & mTypeMask {
	case mCode:
		return 0
	case mStr:
		k := int(c.mode & 63)
		if k >= len(c.sp.strs) {
			c.mode = mCode
			return 0
		}
		return c.str(0, k, uint8(c.mode&0xC0))
	case mBlock:
		p := int(c.mode>>8) & 15
		if p >= len(c.sp.block) {
			c.mode = mCode
			return 0
		}
		return c.blockCmt(0, p, int(c.mode&0xFF))
	case mHeredoc:
		return c.heredocLine()
	case mHashRaw:
		return c.hashRaw(0, int(c.aux), c.mode&1 != 0)
	case mLuaStr:
		return c.luaLong(0, int(c.aux), false)
	case mLuaCmt:
		return c.luaLong(0, int(c.aux), true)
	case mCppRaw:
		return c.cppRaw(0, c.aux)
	case mJSX:
		return c.jsxRun(0, int(c.mode&0x7FF), c.mode&0x800 != 0)
	case mRubyDoc:
		if hasAt(s, 0, "=end") {
			c.mode = mCode
		}
		c.emit(len(s), CommentMultiline)
		return len(s)
	}
	c.mode = mCode
	return 0
}

// code scans code from i. With stop set it returns at an unmatched stop
// byte, which it does not consume, so interpolation ends there.
//
// The inner loop handles blanks, plain names, punctuation and operators
// with no calls, so the open token and the scanner state stay in
// registers. Any other token leaves it for step, which runs between park
// and unpark.
func (c *cs) code(i int, stop byte) int {
	s, sp := c.s, c.sp
	saved := c.depth0
	c.depth0 = 0
	val, role := c.val, c.role
	toks, cur, curEnd, lastEnd := c.unpark()
	for i < len(s) {
	fast:
		for i < len(s) {
			b := s[i]
			j := i + 1
			var cls Class
			switch sp.act[b] {
			case aIdent:
				for j+8 <= len(s) {
					if m := ^identBytes(load8(s, j)) & hi8; m != 0 {
						j += bits.TrailingZeros64(m) >> 3
						goto word
					}
					j += 8
				}
				for j < len(s) && isWord(s[j]) {
					j++
				}
			word:
				var nb byte
				if j < len(s) {
					nb = s[j]
				}
				if sp.slowAfter[nb] {
					break fast
				}
				if kw := c.kw; j-i < 64 && kw.lens&(1<<(j-i)) != 0 && kw.first[b] && !(i > 0 && s[i-1] == '.' && (i < 2 || s[i-2] != '.') && sp.memberKw == "") {
					// A keyword candidate: one perfect hash probe.
					if kw.pmul == 0 || len(s) < 8 || (i > 0 && s[i-1] == '.') {
						break fast
					}
					n := j - i
					var k uint64
					if i+8 <= len(s) {
						k = load8(s, i)
					} else {
						k = load8(s, len(s)-8) >> (uint(i+8-len(s)) * 8)
					}
					if n < 8 {
						k &= 1<<(uint(n)*8) - 1
					}
					e := &kw.pents[kw.pslot(k, n)]
					if int(e.n) == n && e.k8 == k {
						if n > 8 {
							break fast
						}
						cls, role = e.c, e.role
						val = e.role == roleValue || e.c.Category() != Keyword || e.c == KeywordType
						break
					}
				}
				flags := sp.nameFlags
				if flags&fCapsConst != 0 && isUpper(b) || flags&(fCmdFirst|fLispCall|fLowerConst) != 0 {
					break fast
				}
				r := role
				val, role = true, 0
				if flags&fGoTypes != 0 && goCand(s, i, j, c.tnext, c.pname, c.pclose) {
					cls, j = c.name(i, j, r)
					break
				}
				if flags&fGoTypes != 0 {
					c.tnext = false
					if r == 0 && nb != '(' {
						c.pname = j + 1
					}
				}
				switch {
				case r == roleFunc:
					cls = NameFunction
				case r == roleType:
					cls = NameClass
				case flags&fCall != 0 && nb == '(' && (flags&fCapsCall == 0 || !isUpper(b)):
					cls = NameFunction
				case flags&fCapsType != 0 && isUpper(b):
					cls = NameClass
				}
			case aSpace:
				for j < len(s) && isSpace(s[j]) {
					j++
				}
				if cur > Error && cur < Generic && curEnd > lastEnd {
					// Blanks join the token before them when it draws no
					// background.
					curEnd = j
					i = j
					continue
				}
			case aPunct:
				if stop != 0 || (b == '.' && j < len(s) && isDigit(s[j]) && !val) {
					break fast
				}
				if b == ':' && j < len(s) && s[j] == '=' {
					j++
					cls = Operator
					val, role = false, 0
					break
				}
				cls = Punctuation
				val = b == ')' || b == ']' || b == '}'
				if b != '.' {
					role = 0
				}
				if b == ')' {
					c.pclose = i + 2
				}
			case aOp:
				cls = Operator
				val, role = false, 0
			case aOther:
			default:
				break fast
			}
			// Emit s[i:j] as cls: extend the open token or close it.
			if cls != cur {
				if curEnd > lastEnd {
					toks = append(toks, tok(curEnd+c.base, cur))
					lastEnd = curEnd
				}
				cur = cls
			}
			curEnd = j
			i = j
		}
		if i >= len(s) {
			break
		}
		c.park(toks, cur, curEnd, lastEnd)
		c.val, c.role = val, role
		k := c.step(i, stop)
		if k < 0 {
			c.depth0 = saved
			return i
		}
		toks, cur, curEnd, lastEnd = c.unpark()
		val, role = c.val, c.role
		i = k
	}
	c.park(toks, cur, curEnd, lastEnd)
	c.val, c.role, c.depth0 = val, role, saved
	return i
}

// step scans one token at i with the general rules and returns its end,
// or -1 at an unmatched stop byte.
func (c *cs) step(i int, stop byte) int {
	s, sp := c.s, c.sp
	b := s[i]
	j := i + 1
	switch sp.act[b] {
	case aIdent:
		j = c.identEnd(j)
		if j < len(s) && sp.affix[s[j]] && hasWord(sp.prefixes, s[i:j]) {
			if k := c.prefixed(i, j); k > j {
				return k
			}
		}
		r := c.role
		c.role = 0
		if j-i < 64 && c.kw.lens&(1<<(j-i)) != 0 && c.kw.first[b] {
			if e, ok := c.keyword(i, j); ok {
				c.emit(j, e.c)
				c.role = e.role
				c.val = e.role == roleValue || e.c.Category() != Keyword || e.c == KeywordType
				return j
			}
		}
		c.val = true
		cls := Text
		if sp.nameFlags != 0 {
			cls, j = c.name(i, j, r)
		} else if r == roleFunc {
			cls = NameFunction
		} else if r == roleType {
			cls = NameClass
		}
		c.emit(j, cls)
		return j
	case aPunct:
		if stop != 0 && c.stopAt(b, stop) {
			return -1
		}
		if b == '.' && j < len(s) && isDigit(s[j]) && !c.val {
			return c.number(i)
		}
		if b == ':' && j < len(s) && s[j] == '=' {
			c.emit(i+2, Operator)
			c.val, c.role = false, 0
			return i + 2
		}
		c.emit(j, Punctuation)
		c.val = b == ')' || b == ']' || b == '}'
		if b != '.' {
			c.role = 0
		}
		if b == ')' {
			c.pclose = i + 2
		}
		return j
	case aDigit:
		return c.number(i)
	case aSpecial:
		if k := c.special(i); k > i {
			return k
		}
		if stop != 0 && c.stopAt(b, stop) {
			return -1
		}
		cls := Text
		switch sp.act0[b] {
		case aOp:
			cls = Operator
		case aPunct:
			cls = Punctuation
		default:
			if b == '.' {
				cls = Punctuation
			}
		}
		c.emit(j, cls)
		c.val = b == ')' || b == ']' || b == '}'
		return j
	}
	c.emit(j, Text)
	return j
}

func (c *cs) number(i int) int {
	j, cls := scanNumber(c.s, i)
	c.emit(j, cls)
	c.val = true
	c.role = 0
	return j
}

// keyword looks s[i:j] up in the keyword table. A name after a dot is a
// member, not a keyword, unless it is the language's member keyword.
func (c *cs) keyword(i, j int) (kwEnt, bool) {
	s := c.s
	if i > 0 && s[i-1] == '.' && (i < 2 || s[i-2] != '.') && (c.sp.memberKw == "" || s[i:j] != c.sp.memberKw) {
		return kwEnt{}, false
	}
	return c.kw.findAt(s, i, j)
}

// name classes the name s[i:j] that is no keyword, after a keyword with
// role r. It may extend the name, as for a Rust macro!.
func (c *cs) name(i, j int, r uint8) (Class, int) {
	s, flags := c.s, c.sp.flags
	member := i > 0 && s[i-1] == '.' && (i < 2 || s[i-2] != '.')
	if flags&fGoTypes != 0 {
		if goCand(s, i, j, c.tnext, c.pname, c.pclose) {
			tn := c.tnext
			c.tnext = false
			if t, keep := c.goType(i, j, tn, member, c.pname, c.pclose); t {
				if keep {
					c.tnext = true
					return Text, j
				}
				if r == 0 {
					c.pname = j + 1
					return NameClass, j
				}
			}
		}
		c.tnext = false
		if r == 0 && !(j < len(s) && s[j] == '(') {
			c.pname = j + 1
		}
	}
	switch {
	case r == roleFunc:
		return NameFunction, j
	case r == roleType:
		return NameClass, j
	case flags&fLispCall != 0 && i > 0 && s[i-1] == '(':
		return NameFunction, j
	case flags&fCmdFirst != 0 && i == skipSpace(s, 0):
		return NameFunction, j
	case flags&fMacroBang != 0 && j < len(s) && s[j] == '!' && (j+1 >= len(s) || s[j+1] != '='):
		return NameFunctionMagic, j + 1
	case flags&fKeySym != 0 && j < len(s) && s[j] == ':' && (j+1 >= len(s) || s[j+1] != ':') && !member:
		return StringSymbol, j + 1
	case flags&fCall != 0 && j < len(s) && s[j] == '(' && (flags&fCapsCall == 0 || !isUpper(s[i])):
		return NameFunction, j
	case flags&fCapsConst != 0 && allCaps(s[i:j]):
		return NameConstant, j
	case flags&fCapsType != 0 && isUpper(s[i]):
		return NameClass, j
	case flags&fLowerConst != 0 && isLower(s[i]):
		if j+1 < len(s) && s[j] == '/' && isDigit(s[j+1]) {
			return NameFunction, j
		}
		return NameConstant, j
	}
	return Text, j
}

// identEnd continues an identifier at j through the language's extra
// identifier bytes, such as $ in JavaScript.
func (c *cs) identEnd(j int) int {
	s, idc := c.s, &c.sp.idc
	for j < len(s) && idc[s[j]] {
		j++
	}
	return j
}

// stopAt tracks bracket depth for an interpolation that ends at stop, and
// reports whether b is the unmatched stop byte.
func (c *cs) stopAt(b, stop byte) bool {
	switch b {
	case '{', '(', '[':
		c.depth0++
	case '}', ')', ']':
		if c.depth0 == 0 && b == stop {
			return true
		}
		c.depth0--
	}
	return false
}

// park writes the open token to c, for a method that emits with c.emit.
func (c *cs) park(toks []Token, cur Class, curEnd, lastEnd int) {
	if curEnd > lastEnd {
		toks = append(toks, tok(curEnd+c.base, cur))
	}
	c.toks, c.end = toks, curEnd
}

// unpark takes the last token back as the open token, if it ends where
// the scan is.
func (c *cs) unpark() (toks []Token, cur Class, curEnd, lastEnd int) {
	toks, curEnd = c.toks, c.end
	cur, lastEnd = Text, curEnd
	if k := len(toks); k > 0 && toks[k-1].End() == curEnd+c.base {
		cur = toks[k-1].Class()
		toks = toks[:k-1]
		lastEnd = -c.base
		if k > 1 {
			lastEnd = toks[k-2].End() - c.base
		}
	}
	return
}

// special handles a byte that may start a comment, a string or a sigil.
// It returns i when the byte is plain.
func (c *cs) special(i int) int {
	s, sp := c.s, c.sp
	b := s[i]
	if sp.flags&fLuaLong != 0 && b == '-' && hasAt(s, i, "--[") {
		if lvl, ok := luaOpen(s, i+2); ok {
			c.emit(i+2, CommentMultiline)
			return c.luaLong(i+2+lvl+2, lvl, true)
		}
	}
	for p, bp := range sp.block {
		if sp.blockFirst[b] && hasAt(s, i, bp.open) {
			c.emit(i+len(bp.open), blockCls(bp))
			return c.blockCmt(i+len(bp.open), p, 1)
		}
	}
	for _, m := range sp.line {
		if sp.lineFirst[b] && hasAt(s, i, m) && (sp.flags&fCmtFirst == 0 || i == skipSpace(s, 0)) {
			cls := sp.lineCls
			if cls == Text {
				cls = CommentSingle
			}
			c.emit(len(s), cls)
			return len(s)
		}
	}
	if sp.lineStr != "" && hasAt(s, i, sp.lineStr) {
		c.emit(len(s), StringSingle)
		return len(s)
	}
	for k, sk := range sp.strs {
		if sp.strFirst[b] && hasAt(s, i, sk.open) {
			c.emit(i+len(sk.open), sk.cls)
			c.val = true
			return c.str(i+len(sk.open), k, 0)
		}
	}
	for _, sg := range sp.sigils {
		if b == sg.b && (!sg.first || i == 0) && i+1 < len(s) && (isAlpha(s[i+1]) || s[i+1] == '_') {
			j := c.identEnd(i + 2)
			c.emit(j, sg.cls)
			c.val = true
			return j
		}
	}
	switch b {
	case '\\':
		if sp.flags&fBackslashCmd != 0 {
			j := i + 1
			if j < len(s) && !isWord(s[j]) {
				j++
			}
			for j < len(s) && isAlpha(s[j]) {
				j++
			}
			c.emit(j, Keyword)
			return j
		}
	case '#':
		if sp.flags&fPreproc != 0 && i == skipSpace(s, 0) {
			return c.preproc(i)
		}
		if sp.flags&fRustAttr != 0 && (hasAt(s, i, "#[") || hasAt(s, i, "#![")) {
			j := i + 2
			if s[i+1] == '!' {
				j++
			}
			c.emit(j, Punctuation)
			k := j
			for k < len(s) && (isWord(s[k]) || (s[k] == ':' && k+1 < len(s) && s[k+1] == ':') || (s[k] == ':' && k > 0 && s[k-1] == ':')) {
				k++
			}
			c.emit(k, NameDecorator)
			c.val, c.role = false, 0
			if c.depth < 8 {
				c.depth++
				k = c.code(k, ']')
				c.depth--
			}
			if k < len(s) {
				c.emit(k+1, Punctuation)
				k++
			}
			return k
		}
		if sp.flags&fSwiftRaw != 0 {
			n := 0
			for i+n < len(s) && s[i+n] == '#' {
				n++
			}
			if i+n < len(s) && s[i+n] == '"' {
				c.emit(i+n+1, StringDouble)
				c.val = true
				return c.hashRaw(i+n+1, n, true)
			}
		}
	case '@':
		j := i + 1
		if sp.flags&fAtVar != 0 && j < len(s) && s[j] == '@' {
			j++
		}
		if j < len(s) && (isAlpha(s[j]) || s[j] == '_') {
			for j < len(s) && (sp.isIdent(s[j]) || (s[j] == '.' && sp.flags&fDecorator != 0 && j+1 < len(s) && isAlpha(s[j+1]))) {
				j++
			}
			if sp.flags&fAtVar != 0 {
				c.emit(j, NameVariableInstance)
			} else {
				c.emit(j, NameDecorator)
			}
			c.val = true
			return j
		}
	case '$':
		j := i + 1
		if j < len(s) && s[j] == '$' {
			j++
		}
		k := j
		for k < len(s) && sp.isIdent(s[k]) {
			k++
		}
		if k > j && k+1 < len(s) && s[k] == ':' && isAlpha(s[k+1]) {
			c.emit(c.identEnd(k+1), NameBuiltin)
			c.val = true
			return c.identEnd(k + 1)
		}
		if k > j || j > i+1 {
			c.emit(k, NameVariable)
			c.val = true
			return k
		}
	case '/':
		if sp.flags&fRegex != 0 && !c.val {
			if j := regexEnd(s, i+1, '/'); j > 0 {
				for j < len(s) && isAlpha(s[j]) {
					j++
				}
				c.emit(j, StringRegex)
				c.val = true
				return j
			}
		}
	case '\'':
		if sp.flags&fCharLit != 0 {
			if j := charEnd(s, i); j > 0 {
				c.emit(j, StringChar)
				c.val = true
				return j
			}
		}
		if sp.flags&fLifetime != 0 && i+1 < len(s) && (isAlpha(s[i+1]) || s[i+1] == '_') {
			j := i + 1
			for j < len(s) && isWord(s[j]) {
				j++
			}
			c.emit(j, NameLabel)
			return j
		}
	case ':':
		if sp.flags&fSymbol != 0 && i+1 < len(s) && (isAlpha(s[i+1]) || s[i+1] == '_' || s[i+1] == '"') && (i == 0 || (s[i-1] != ':' && !sp.isIdent(s[i-1]))) {
			if s[i+1] == '"' {
				c.emit(i+2, StringSymbol)
				return c.strTo(i+2, '"', StringSymbol)
			}
			j := i + 1
			for j < len(s) && (sp.isIdent(s[j]) || s[j] == '?' || s[j] == '!') {
				j++
			}
			c.emit(j, StringSymbol)
			c.val = true
			return j
		}
		if sp.flags&fTypeAfterColon != 0 && (i+1 >= len(s) || s[i+1] != ':') && (i == 0 || s[i-1] != ':') {
			c.emit(i+1, Punctuation)
			j := skipSpace(s, i+1)
			c.emit(j, Text)
			if j < len(s) && (isAlpha(s[j]) || s[j] == '_') {
				k := j
				for k < len(s) && sp.isIdent(s[k]) {
					k++
				}
				if c.kw.lookup(s[j:k]) == Text {
					c.emit(k, NameClass)
					c.val = true
					return k
				}
			}
			c.val = false
			return j
		}
	case '<':
		if sp.flags&fPHPHeredoc != 0 && hasAt(s, i, "<<<") {
			if j := c.heredocOpen(i+3, 4|1); j > 0 {
				return j
			}
		}
		if sp.flags&fHeredoc != 0 && hasAt(s, i, "<<") && !hasAt(s, i, "<<<") {
			j := i + 2
			f := uint16(0)
			if j < len(s) && (s[j] == '~' || s[j] == '-') {
				f |= 1
				j++
			}
			if j < len(s) && (s[j] == '\'' || s[j] == '"' || isUpper(s[j]) || (f != 0 && isAlpha(s[j]))) {
				if k := c.heredocOpen(j, f); k > 0 {
					return k
				}
			}
		}
		if sp.flags&fJSX != 0 && !c.val {
			if j := c.jsx(i); j > i {
				return j
			}
		}
	case '[':
		if sp.flags&fLuaLong != 0 {
			if lvl, ok := luaOpen(s, i); ok {
				c.emit(i+lvl+2, StringDouble)
				c.val = true
				return c.luaLong(i+lvl+2, lvl, false)
			}
		}
	case '%':
		if sp.flags&fPercentLit != 0 && !c.val && i+1 < len(s) {
			j := i + 1
			if j < len(s) && isAlpha(s[j]) && j+1 < len(s) && !isWord(s[j+1]) && !isSpace(s[j+1]) {
				j++
			}
			if j < len(s) {
				if cl := closer(s[j]); cl != 0 {
					k := matchClose(s, j, s[j], cl)
					cls := StringOther
					if s[i+1] == 'r' {
						cls = StringRegex
					} else if s[i+1] == 'i' || s[i+1] == 's' {
						cls = StringSymbol
					}
					c.emit(k, cls)
					c.val = true
					return k
				}
			}
		}
	}
	return i
}

func closer(b byte) byte {
	switch b {
	case '(':
		return ')'
	case '[':
		return ']'
	case '{':
		return '}'
	case '<':
		return '>'
	case '|', '!', '/', '^':
		return b
	}
	return 0
}

func blockCls(bp blockPair) Class {
	if bp.cls != Text {
		return bp.cls
	}
	return CommentMultiline
}

// matchClose returns the index after the close byte that matches the open
// byte at i, or len(s).
func matchClose(s string, i int, open, close byte) int {
	d := 0
	for j := i; j < len(s); j++ {
		switch s[j] {
		case '\\':
			j++
		case open:
			if open == close && j > i {
				return j + 1
			}
			d++
		case close:
			d--
			if d == 0 {
				return j + 1
			}
		}
	}
	return len(s)
}

// regexEnd returns the index after the closing delimiter of a regex body
// that starts at i, or 0 when the line has none.
func regexEnd(s string, i int, delim byte) int {
	if i >= len(s) || s[i] == ' ' || s[i] == delim {
		return 0
	}
	in := false
	for j := i; j < len(s); j++ {
		switch s[j] {
		case '\\':
			j++
		case '[':
			in = true
		case ']':
			in = false
		default:
			if s[j] == delim && !in {
				return j + 1
			}
		}
	}
	return 0
}

// charEnd returns the index after a character literal at i, or 0.
func charEnd(s string, i int) int {
	j := i + 1
	if j >= len(s) {
		return 0
	}
	if s[j] == '\\' {
		for k := j + 1; k < len(s) && k < j+12; k++ {
			if s[k] == '\'' && k > j+1 {
				return k + 1
			}
		}
		return 0
	}
	if s[j] == '\'' {
		return 0
	}
	n := 1
	if s[j] >= 0x80 {
		for n < 4 && j+n < len(s) && s[j+n]&0xC0 == 0x80 {
			n++
		}
	}
	if j+n < len(s) && s[j+n] == '\'' {
		return j + n + 1
	}
	return 0
}

func luaOpen(s string, i int) (int, bool) {
	if i >= len(s) || s[i] != '[' {
		return 0, false
	}
	j := i + 1
	for j < len(s) && s[j] == '=' {
		j++
	}
	if j < len(s) && s[j] == '[' {
		return j - i - 1, true
	}
	return 0, false
}

func (c *cs) luaLong(i, lvl int, cmt bool) int {
	s := c.s
	cls := StringDouble
	if cmt {
		cls = CommentMultiline
	}
	for j := i; j < len(s); j++ {
		if s[j] == ']' {
			k := j + 1
			for k < len(s) && s[k] == '=' {
				k++
			}
			if k-j-1 == lvl && k < len(s) && s[k] == ']' {
				c.emit(k+1, cls)
				c.mode = mCode
				return k + 1
			}
		}
	}
	c.emit(len(s), cls)
	if cmt {
		c.mode = mLuaCmt
	} else {
		c.mode = mLuaStr
	}
	c.aux = uint32(lvl)
	return len(s)
}

func (c *cs) blockCmt(i, p, depth int) int {
	s := c.s
	bp := c.sp.block[p]
	cls := blockCls(bp)
	for j := i; j < len(s); {
		if hasAt(s, j, bp.close) {
			depth--
			j += len(bp.close)
			if depth <= 0 || !bp.nest {
				c.emit(j, cls)
				c.mode = mCode
				return j
			}
			continue
		}
		if bp.nest && hasAt(s, j, bp.open) {
			if depth < 255 {
				depth++
			}
			j += len(bp.open)
			continue
		}
		j++
	}
	c.emit(len(s), cls)
	c.mode = uint16(mBlock | p<<8 | depth)
	return len(s)
}

// preproc reads a C preprocessor directive at i.
func (c *cs) preproc(i int) int {
	s := c.s
	j := skipSpace(s, i+1)
	k := j
	for k < len(s) && isWord(s[k]) {
		k++
	}
	word := s[j:k]
	c.emit(k, CommentPreproc)
	c.val = false
	if word == "include" || word == "import" || word == "include_next" {
		m := skipSpace(s, k)
		if m < len(s) && s[m] == '<' {
			e := m + 1
			for e < len(s) && s[e] != '>' {
				e++
			}
			if e < len(s) {
				e++
			}
			c.emit(m, Text)
			c.emit(e, CommentPreprocFile)
			return e
		}
	}
	if word == "define" || word == "undef" || word == "ifdef" || word == "ifndef" {
		m := skipSpace(s, k)
		e := m
		for e < len(s) && isWord(s[e]) {
			e++
		}
		if e > m {
			c.emit(m, Text)
			c.emit(e, NameConstant)
			return e
		}
	}
	return k
}

// goCand is the cheap test before goType: whether s[i:j] may be in a type
// position at all.
func goCand(s string, i, j int, tnext bool, pname, pclose int) bool {
	if tnext || (j < len(s) && s[j] == '{') {
		return true
	}
	if i == 0 || (j < len(s) && s[j] == '(') {
		return false
	}
	switch s[i-1] {
	case ']', '[', '(', '*':
		return true
	case ' ', '\t':
		e := i - 1
		for e > 0 && isSpace(s[e-1]) {
			e--
		}
		return e+1 == pname || e+1 == pclose
	}
	return false
}

// goType reports whether the Go name s[i:j] is in a type position, and
// whether it is a package name whose qualified name is the type.
func (c *cs) goType(i, j int, tnext, member bool, pname, pclose int) (isType, pkg bool) {
	s := c.s
	if j < len(s) && s[j] == '(' {
		return false, false
	}
	if !tnext && i > 0 && j < len(s) && s[j] != '{' {
		switch s[i-1] {
		case ' ', '\t', ']', '*', '[', '(':
		default:
			return false, false
		}
	}
	typ := tnext && !member
	if member && tnext {
		typ = true
	}
	if !typ && i > 0 {
		k := i - 1
		for k > 0 && s[k] == '*' {
			k--
		}
		if s[k] == ']' || (s[k] == '[' && k < i-1) || (s[k] == '(' && k > 0 && s[k-1] == '.') {
			typ = true
		}
	}
	if !typ && j < len(s) && s[j] == '{' {
		typ = true
	}
	if !typ && !member && i > 1 {
		// ") Name" after a signature, and "name Type" in a declaration.
		k := i - 1
		for k > 0 && s[k] == '*' {
			k--
		}
		if isSpace(s[k]) {
			e := k
			for e > 0 && isSpace(s[e-1]) {
				e--
			}
			if e > 0 && e+1 == pname {
				typ = true
			} else if e > 0 && e+1 == pclose && c.inSig() {
				typ = true
			}
		}
	}
	if !typ {
		return false, false
	}
	if j+1 < len(s) && s[j] == '.' && isAlpha(s[j+1]) && !member {
		return true, true
	}
	return true, false
}

// inSig reports whether the line holds a func signature.
func (c *cs) inSig() bool {
	if c.sig == 0 {
		s := c.s
		i := skipSpace(s, 0)
		c.sig = -1
		if hasAt(s, i, "func") || hasAt(s, i, "}") || hasAt(s, i, "type ") {
			c.sig = 1
		}
	}
	return c.sig > 0
}

func (sp *codeSpec) isIdentX(b byte) bool {
	for i := 0; i < len(sp.extra); i++ {
		if sp.extra[i] == b {
			return true
		}
	}
	return false
}

// callNext reports whether ( follows j, after spaces when the language
// allows them.
func (c *cs) callNext(j int) bool {
	s := c.s
	if j < len(s) && s[j] == '(' {
		return true
	}
	return false
}

func allCaps(w string) bool {
	if len(w) < 2 {
		return false
	}
	letters := 0
	for i := 0; i < len(w); i++ {
		b := w[i]
		switch {
		case isUpper(b):
			letters++
		case isDigit(b) || b == '_':
		default:
			return false
		}
	}
	return letters > 0 && isUpper(w[0])
}

func hasWord(list, w string) bool {
	for f := range fields(list) {
		if f == w {
			return true
		}
	}
	return false
}

// prefixed reads a string with a prefix word s[i:j].
func (c *cs) prefixed(i, j int) int {
	s, sp := c.s, c.sp
	word := s[i:j]
	raw := false
	interp := false
	for k := 0; k < len(word); k++ {
		switch word[k] {
		case 'r', 'R':
			raw = true
		case 'f', 'F', 's', '$':
			interp = true
		}
	}
	if sp.flags&fRustRaw != 0 && raw {
		n := 0
		for j+n < len(s) && s[j+n] == '#' {
			n++
		}
		if j+n < len(s) && s[j+n] == '"' {
			c.emit(j, StringAffix)
			c.emit(j+n+1, StringDouble)
			c.val = true
			return c.hashRaw(j+n+1, n, false)
		}
		return j
	}
	if sp.flags&fCppRaw != 0 && word[len(word)-1] == 'R' && s[j] == '"' {
		k := j + 1
		for k < len(s) && k < j+18 && s[k] != '(' && s[k] != ' ' && s[k] != '"' {
			k++
		}
		if k < len(s) && s[k] == '(' {
			c.emit(j, StringAffix)
			c.emit(k+1, StringDelimiter)
			c.val = true
			return c.cppRaw(k+1, hashWord(s[j+1:k], false))
		}
		return j
	}
	if s[j] == '#' {
		return j
	}
	for k, sk := range sp.strs {
		if hasAt(s, j, sk.open) {
			c.emit(j, StringAffix)
			c.emit(j+len(sk.open), sk.cls)
			c.val = true
			var f uint8
			if raw {
				f |= pRaw
			}
			if interp {
				f |= pInterp
			}
			return c.str(j+len(sk.open), k, f)
		}
	}
	return j
}

// str scans the body of strs[k] from i. f holds prefix flags.
func (c *cs) str(i, k int, f uint8) int {
	s := c.s
	sk := c.sp.strs[k]
	raw := sk.flags&sRaw != 0 || f&pRaw != 0
	interp := sk.flags & (sDollar | sHash | sParen | sBrace | sDollarBrace)
	if f&pInterp != 0 && interp == 0 {
		interp = sBrace
	}
	if raw && f&pInterp == 0 {
		interp = 0
	}
	cl := sk.close
	for j := i; j < len(s); {
		b := s[j]
		if b == cl[0] && hasAt(s, j, cl) {
			if sk.flags&sDouble != 0 && hasAt(s, j+len(cl), cl) {
				j += 2 * len(cl)
				continue
			}
			c.emit(j+len(cl), sk.cls)
			c.mode = mCode
			return j + len(cl)
		}
		switch {
		case b == '\\' && !raw:
			if j+1 < len(s) && interp&sParen != 0 && s[j+1] == '(' {
				c.emit(j, sk.cls)
				j = c.interp(j, j+2, ')')
				continue
			}
			c.emit(j, sk.cls)
			e := j + 2
			if e > len(s) {
				e = len(s)
			}
			for e < len(s) && s[e]&0xC0 == 0x80 {
				e++
			}
			c.emit(e, StringEscape)
			j = e
			continue
		case b == '$' && interp&(sDollar|sDollarBrace) != 0 && j+1 < len(s):
			if s[j+1] == '{' {
				c.emit(j, sk.cls)
				j = c.interp(j, j+2, '}')
				continue
			}
			if interp&sDollar != 0 && (isAlpha(s[j+1]) || s[j+1] == '_') {
				c.emit(j, sk.cls)
				e := j + 1
				for e < len(s) && isWord(s[e]) {
					e++
				}
				c.emit(e, StringInterpol)
				j = e
				continue
			}
		case b == '#' && interp&sHash != 0 && j+1 < len(s) && s[j+1] == '{':
			c.emit(j, sk.cls)
			j = c.interp(j, j+2, '}')
			continue
		case b == '{' && interp&sBrace != 0:
			if j+1 < len(s) && s[j+1] == '{' {
				c.emit(j, sk.cls)
				c.emit(j+2, StringEscape)
				j += 2
				continue
			}
			c.emit(j, sk.cls)
			j = c.interp(j, j+1, '}')
			continue
		}
		j++
	}
	c.emit(len(s), sk.cls)
	if sk.flags&sMulti != 0 || (len(s) > 0 && s[len(s)-1] == '\\' && !raw) {
		c.mode = uint16(mStr | k | int(f))
	} else {
		c.mode = mCode
	}
	return len(s)
}

// strTo scans a simple string to the close byte.
func (c *cs) strTo(i int, close byte, cls Class) int {
	s := c.s
	for j := i; j < len(s); j++ {
		if s[j] == '\\' {
			j++
			continue
		}
		if s[j] == close {
			c.emit(j+1, cls)
			return j + 1
		}
	}
	c.emit(len(s), cls)
	return len(s)
}

// interp scans an interpolation whose opener spans [o, i) and whose code
// ends at close.
func (c *cs) interp(o, i int, close byte) int {
	c.emit(i, StringInterpol)
	if c.depth >= 8 {
		return i
	}
	c.depth++
	mode, aux := c.mode, c.aux
	val, role := c.val, c.role
	c.mode = mCode
	j := c.code(i, close)
	c.mode, c.aux = mode, aux
	c.val, c.role = val, role
	c.depth--
	if j < len(c.s) {
		c.emit(j+1, StringInterpol)
		return j + 1
	}
	return j
}

func (c *cs) hashRaw(i, n int, swift bool) int {
	s := c.s
	for j := i; j < len(s); j++ {
		if s[j] == '"' {
			k := j + 1
			for k < len(s) && k-j-1 < n && s[k] == '#' {
				k++
			}
			if k-j-1 == n {
				c.emit(k, StringDouble)
				c.mode = mCode
				return k
			}
		}
	}
	c.emit(len(s), StringDouble)
	c.mode = mHashRaw
	if swift {
		c.mode |= 1
	}
	c.aux = uint32(n)
	return len(s)
}

func (c *cs) cppRaw(i int, h uint32) int {
	s := c.s
	for j := i; j < len(s); j++ {
		if s[j] != ')' {
			continue
		}
		k := j + 1
		for k < len(s) && k < j+18 && s[k] != '"' {
			k++
		}
		if k < len(s) && s[k] == '"' && hashWord(s[j+1:k], false) == h {
			c.emit(j, StringDouble)
			c.emit(k+1, StringDelimiter)
			c.mode = mCode
			return k + 1
		}
	}
	c.emit(len(s), StringDouble)
	c.mode, c.aux = mCppRaw, h
	return len(s)
}

// heredocOpen reads a heredoc delimiter at i, after the << marker. f
// holds the heredoc flags. It returns 0 when there is no delimiter.
func (c *cs) heredocOpen(i int, f uint16) int {
	s := c.s
	j := i
	q := byte(0)
	if j < len(s) && (s[j] == '\'' || s[j] == '"' || s[j] == '`') {
		q = s[j]
		j++
	}
	k := j
	for k < len(s) && isWord(s[k]) {
		k++
	}
	if k == j {
		return 0
	}
	e := k
	if q != 0 {
		if e >= len(s) || s[e] != q {
			return 0
		}
		e++
		if q == '\'' {
			f |= 2
		}
	}
	c.emit(e, StringHeredoc)
	c.hd, c.hdf, c.hdSet = hashWord(s[j:k], false), f, true
	c.val = true
	return e
}

func (c *cs) heredocLine() int {
	s := c.s
	i := 0
	if c.mode&1 != 0 {
		i = skipSpace(s, 0)
	}
	k := i
	for k < len(s) && isWord(s[k]) {
		k++
	}
	if k > i && hashWord(s[i:k], false) == c.aux && (k == len(s) || !isWord(s[k])) {
		rest := skipSpace(s, k)
		php := c.mode&4 != 0
		if rest == len(s) || php {
			c.emit(k, StringHeredoc)
			c.mode, c.aux = mCode, 0
			return k
		}
	}
	c.emit(len(s), StringHeredoc)
	return len(s)
}

// number reads a number literal at i.

func scanNumber(s string, i int) (int, Class) {
	j := i
	n := len(s)
	if s[j] == '0' && j+1 < n {
		switch s[j+1] | 0x20 {
		case 'x':
			j += 2
			for j < n && (isHex(s[j]) || s[j] == '_' || s[j] == '.' && j+1 < n && isHex(s[j+1])) {
				j++
			}
			if j < n && s[j]|0x20 == 'p' {
				j++
				if j < n && (s[j] == '+' || s[j] == '-') {
					j++
				}
				for j < n && isDigit(s[j]) {
					j++
				}
			}
			return suffix(s, j), NumberHex
		case 'b':
			if j+2 < n && (s[j+2] == '0' || s[j+2] == '1') {
				j += 2
				for j < n && (s[j] == '0' || s[j] == '1' || s[j] == '_') {
					j++
				}
				return suffix(s, j), NumberBin
			}
		case 'o':
			j += 2
			for j < n && ((s[j] >= '0' && s[j] <= '7') || s[j] == '_') {
				j++
			}
			return suffix(s, j), NumberOct
		}
	}
	cls := NumberInteger
	for j < n && (isDigit(s[j]) || s[j] == '_') {
		j++
	}
	if j < n && s[j] == '.' && (j+1 >= n || (s[j+1] != '.' && !isAlpha(s[j+1]) && s[j+1] != '_')) {
		cls = NumberFloat
		j++
		for j < n && (isDigit(s[j]) || s[j] == '_') {
			j++
		}
	}
	if j < n && s[j]|0x20 == 'e' {
		k := j + 1
		if k < n && (s[k] == '+' || s[k] == '-') {
			k++
		}
		if k < n && isDigit(s[k]) {
			cls = NumberFloat
			j = k
			for j < n && (isDigit(s[j]) || s[j] == '_') {
				j++
			}
		}
	}
	return suffix(s, j), cls
}

func suffix(s string, j int) int {
	for j < len(s) && isWord(s[j]) {
		j++
	}
	return j
}
