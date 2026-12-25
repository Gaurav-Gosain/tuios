package glint

import (
	"math/bits"
	"sync/atomic"
)

const (
	fCall uint64 = 1 << iota
	fCapsType
	fCapsConst
	fPreproc
	fDecorator
	fAtVar
	fDollarVar
	fRegex
	fRustAttr
	fLifetime
	fMacroBang
	fSymbol
	fHeredoc
	fPHPHeredoc
	fCharLit
	fLuaLong
	fCppRaw
	fRustRaw
	fSwiftRaw
	fRubyDoc
	fKeySym
	fCapsCall
	fDollarCall
	fJSX
	fPercentLit
	fPerlQuote
	fTypeAfterColon
	fNoCallSpace
	fGoTypes
	fCmtFirst
	fBackslashCmd
	fCmdFirst
	fLispCall
	fLowerConst
	fNoMemberCall
	fProp
	fKeyColon
	fKeyBrace
	fNameCls
	fJS
)

const (
	sRaw uint8 = 1 << iota
	sMulti
	sDouble
	sDollar
	sHash
	sParen
	sBrace
	sDollarBrace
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
	line     []string
	docs     []string
	lineCls  Class
	block    []blockPair
	strs     []strKind
	prefixes string
	kw       []kwGroup
	ci       bool
	extra    string
	startX   string
	ops      string
	punct    string
	lineStr  string
	memberKw string
	sigils   []sigil
	firstCls Class
	nameCls  Class

	lazy lazyKw
	kwt  atomic.Pointer[kwTable]
	*codeTab
}

type sigil struct {
	b     byte
	cls   Class
	first bool
	loose bool
}

type codeTab struct {
	act       [256]uint8
	opSet     [4]uint64
	punctSet  [4]uint64
	cb        [256]uint8
	nameFlags uint64
}

const (
	cbIdent uint8 = 1 << iota
	cbAffix
	cbSlowAfter
	cbLineFirst
	cbBlockFirst
	cbStrFirst
)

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
	mStr      = 1 << 12
	mBlock    = 2 << 12
	mHeredoc  = 3 << 12
	mHashRaw  = 4 << 12
	mLuaStr   = 5 << 12
	mLuaCmt   = 6 << 12
	mCppRaw   = 7 << 12
	mRubyDoc  = 8 << 12
	mJSX      = 9 << 12
	mJSXExpr  = 10 << 12
	mTypeMask = 0xF << 12
)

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
		if isWord(byte(c)) {
			sp.cb[c] |= cbIdent
		}
	}
	for i := 0; i < len(sp.extra); i++ {
		sp.cb[sp.extra[i]] |= cbIdent
	}
	for c := 0; c < 256; c++ {
		switch sp.act[c] {
		case aOp:
			sp.opSet[c>>6] |= 1 << (c & 63)
		case aPunct:
			sp.punctSet[c>>6] |= 1 << (c & 63)
		}
	}
	if sp.prefixes != "" {
		for _, b := range [...]byte{'"', '\'', '#'} {
			sp.cb[b] |= cbAffix | cbSlowAfter
		}
	}
	sp.nameFlags = sp.flags & (fGoTypes | fMacroBang | fKeySym | fCall | fCapsConst | fCapsType | fCapsCall | fCmdFirst | fLispCall | fLowerConst | fNoMemberCall | fProp | fKeyColon | fKeyBrace | fNameCls)
	if sp.lineCls == Text {
		sp.lineCls = CommentSingle
	}
	for _, m := range sp.line {
		sp.cb[m[0]] |= cbLineFirst
	}
	for _, m := range sp.docs {
		sp.cb[m[0]] |= cbLineFirst
	}
	for _, bp := range sp.block {
		sp.cb[bp.open[0]] |= cbBlockFirst
	}
	for _, k := range sp.strs {
		sp.cb[k.open[0]] |= cbStrFirst
	}
	for i := 0; i < len(sp.extra); i++ {
		sp.cb[sp.extra[i]] |= cbSlowAfter
	}
	if sp.flags&fMacroBang != 0 {
		sp.cb['!'] |= cbSlowAfter
	}
	if sp.flags&fKeySym != 0 {
		sp.cb[':'] |= cbSlowAfter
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

func (sp *codeSpec) isIdent(c byte) bool { return sp.cb[c]&cbIdent != 0 }

type cs struct {
	lx
	sp     *codeSpec
	kw     *kwTable
	mode   uint16
	aux    uint32
	val    bool
	role   uint8
	depth  int
	depth0 int
	hd     uint32
	hdf    uint16
	hdSet  bool
	tnext  bool
	pname  int
	pclose int
	sig    int8
	noProp bool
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
		if sp.flags&fJSX != 0 && c.aux != 0 {
			i = c.resumeJSX(i)
		}
	} else if len(s) > 1 && s[0] == '#' && s[1] == '!' && !hasAt(s, 0, "#![") {
		c.emit(len(s), CommentHashbang)
		i = len(s)
	} else if sp.flags&fRubyDoc != 0 && hasAt(s, 0, "=begin") {
		c.emit(len(s), CommentMultiline)
		c.mode, i = mRubyDoc, len(s)
	} else if base == 0 && len(s) > 0 && isSpace(s[0]) {
		if k := skipSpace(s, 0); k < len(s) {
			c.end, i = k, k
		}
	}
	if i < len(s) {
		c.codeLoop(i, 0)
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
	case mJSXExpr:
		c.mode = mCode
		return 0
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

func (c *cs) code(i int, stop byte) int {
	saved := c.depth0
	c.depth0 = 0
	j := c.codeLoop(i, stop)
	c.depth0 = saved
	return j
}

func (c *cs) codeLoop(i int, stop byte) int {
	s, sp := c.s, c.sp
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
				if sp.cb[nb]&cbSlowAfter != 0 {
					break fast
				}
				if kw := c.kw; j-i < 64 && kw.possible(b, j-i) && !(i > 0 && s[i-1] == '.' && (i < 2 || s[i-2] != '.') && sp.memberKw == "") {
					if kw.ci || len(s) < 8 || (i > 0 && s[i-1] == '.') {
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
					x := k ^ uint64(n)*phi64
					if n > 8 {
						x ^= load8(s, j-8) * kwTail
					}
					e := &kw.pents[kw.pslot(x)]
					if int(e.n) == n && e.k8 == k {
						if n > 8 {
							break fast
						}
						cls, role = e.c, e.role
						if cls == KeywordNamespace {
							c.noProp = true
						}
						val = e.role == roleValue || e.c.Category() != Keyword || e.c == KeywordType
						break
					}
				}
				flags := sp.nameFlags
				if flags&(fCmdFirst|fLispCall|fLowerConst|fNameCls) != 0 {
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
				case flags&fCall != 0 && nb == '(' && (flags&fCapsCall == 0 || !isUpper(b)) && (flags&fNoMemberCall == 0 || i == 0 || s[i-1] != '.'):
					cls = NameFunction
				case flags&fCapsConst != 0 && (isUpper(b) || b == '_' && sp == &pythonSpec) && sp.constant(s[i:j]):
					cls = NameConstant
				case flags&fCapsType != 0 && isUpper(b):
					cls = NameClass
				case flags&fProp != 0 && i >= 2 && s[i-1] == '.' && c.prop(i):
					cls = NameProperty
					if nb == ':' && hasAt(s, j, "::<") {
						cls = NameFunction
					}
				case flags&(fKeyColon|fKeyBrace) != 0 && (nb == ':' && (j+1 >= len(s) || s[j+1] != ':') || nb == '?') && c.keyName(i, j):
					cls = NameProperty
				}
			case aSpace:
				for j < len(s) && isSpace(s[j]) {
					j++
				}
				if cur > Error && cur < Generic && curEnd > lastEnd {
					curEnd = j
					i = j
					continue
				}
			case aPunct:
				if stop != 0 && c.stopAt(b, stop) {
					c.park(toks, cur, curEnd, lastEnd)
					c.val, c.role = val, role
					return i
				}
				if b == '.' && j < len(s) && isDigit(s[j]) && !val {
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
			return i
		}
		toks, cur, curEnd, lastEnd = c.unpark()
		val, role = c.val, c.role
		i = k
	}
	c.park(toks, cur, curEnd, lastEnd)
	c.val, c.role = val, role
	return i
}

func (c *cs) step(i int, stop byte) int {
	s, sp := c.s, c.sp
	b := s[i]
	j := i + 1
	switch sp.act[b] {
	case aIdent:
		j = c.identEnd(j)
		if j < len(s) && sp.cb[s[j]]&cbAffix != 0 && hasWord(sp.prefixes, s[i:j]) {
			if k := c.prefixed(i, j); k > j {
				return k
			}
		}
		r := c.role
		c.role = 0
		if j-i < 64 && c.kw.possible(b, j-i) {
			if e, ok := c.keyword(i, j); ok {
				if e.c == KeywordNamespace {
					c.noProp = true
				}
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
		if sp.flags&fJS != 0 {
			if b == '/' && j < len(s) && s[j] == '/' {
				c.emit(len(s), CommentSingle)
				return len(s)
			}
			if b == '"' || b == '\'' {
				cls := StringDouble
				if b == '\'' {
					cls = StringSingle
				}
				k := j
				for k < len(s) && s[k] != b && s[k] != '\\' {
					k++
				}
				if k < len(s) && s[k] == b {
					c.val = true
					c.emit(k+1, cls)
					return k + 1
				}
			}
		}
		if k := c.special(i); k > i {
			return k
		}
		if stop != 0 && c.stopAt(b, stop) {
			return -1
		}
		cls := Text
		switch {
		case sp.opSet[b>>6]&(1<<(b&63)) != 0:
			cls = Operator
		case sp.punctSet[b>>6]&(1<<(b&63)) != 0 || b == '.':
			cls = Punctuation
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

func (c *cs) keyword(i, j int) (kwEnt, bool) {
	s := c.s
	if i > 0 && s[i-1] == '.' && (i < 2 || s[i-2] != '.') && (c.sp.memberKw == "" || s[i:j] != c.sp.memberKw) {
		return kwEnt{}, false
	}
	return c.kw.findAt(s, i, j)
}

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
		if c.sp.firstCls != Text {
			return c.sp.firstCls, j
		}
		return NameFunction, j
	case flags&fMacroBang != 0 && j < len(s) && s[j] == '!' && (j+1 >= len(s) || s[j+1] != '='):
		return NameFunctionMagic, j + 1
	case flags&fKeySym != 0 && j < len(s) && s[j] == ':' && (j+1 >= len(s) || s[j+1] != ':') && !member:
		return StringSymbol, j + 1
	case flags&fCall != 0 && j < len(s) && s[j] == '(' && (flags&fCapsCall == 0 || !isUpper(s[i])) && (flags&fNoMemberCall == 0 || !member):
		return NameFunction, j
	case flags&fCapsConst != 0 && c.sp.constant(s[i:j]):
		return NameConstant, j
	case flags&fCapsType != 0 && isUpper(s[i]):
		return NameClass, j
	case flags&fProp != 0 && c.prop(i):
		if hasAt(s, j, "::<") {
			return NameFunction, j
		}
		return NameProperty, j
	case flags&(fKeyColon|fKeyBrace) != 0 && c.keyName(i, j):
		return NameProperty, j
	case flags&fLowerConst != 0 && isLower(s[i]):
		if j+1 < len(s) && s[j] == '/' && isDigit(s[j+1]) {
			return NameFunction, j
		}
		return NameConstant, j
	case flags&fNameCls != 0:
		return c.sp.nameCls, j
	}
	return Text, j
}

func (c *cs) prop(i int) bool {
	s := c.s
	if i < 2 || s[i-1] != '.' || c.noProp {
		return false
	}
	b := s[i-2]
	return isWord(b) || b == ')' || b == ']' || b == '?' || b == '!'
}

func (c *cs) keyName(i, j int) bool {
	s := c.s
	if j < len(s) && s[j] == '?' {
		j++
	}
	if j >= len(s) || s[j] != ':' || j+1 < len(s) && s[j+1] == ':' {
		return false
	}
	k := i - 1
	for k >= 0 && isSpace(s[k]) {
		k--
	}
	return k < 0 && c.sp.flags&fKeyColon != 0 || k >= 0 && s[k] == '{'
}

func (c *cs) identEnd(j int) int {
	s, cb := c.s, &c.sp.cb
	for j < len(s) && cb[s[j]]&cbIdent != 0 {
		j++
	}
	return j
}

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

func (c *cs) park(toks []Token, cur Class, curEnd, lastEnd int) {
	if curEnd > lastEnd {
		toks = append(toks, tok(curEnd+c.base, cur))
	}
	c.toks, c.end = toks, curEnd
}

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
		if sp.cb[b]&cbBlockFirst != 0 && (i+1 >= len(s) || len(bp.open) < 2 || s[i+1] == bp.open[1]) && hasAt(s, i, bp.open) && !(bp.cls == CommentSpecial && plainDocOpen(s, i+len(bp.open))) {
			c.emit(i+len(bp.open), blockCls(bp))
			return c.blockCmt(i+len(bp.open), p, 1)
		}
	}
	for _, m := range sp.line {
		if sp.cb[b]&cbLineFirst != 0 && hasAt(s, i, m) && (sp.flags&fCmtFirst == 0 || i == skipSpace(s, 0)) {
			for _, d := range sp.docs {
				if hasAt(s, i, d) && !(d[len(d)-1] == '/' && i+len(d) < len(s) && s[i+len(d)] == '/') {
					c.emit(len(s), CommentSpecial)
					return len(s)
				}
			}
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
		if sp.cb[b]&cbStrFirst != 0 && hasAt(s, i, sk.open) {
			c.emit(i+len(sk.open), sk.cls)
			c.val = true
			return c.str(i+len(sk.open), k, 0)
		}
	}
	for _, sg := range sp.sigils {
		if b == sg.b && (!sg.first || i == 0) && i+1 < len(s) && (isAlpha(s[i+1]) || s[i+1] == '_' || sg.loose && (isDigit(s[i+1]) || s[i+1] == '.' || s[i+1] == '"')) {
			var j int
			if s[i+1] == '"' {
				if j = indexByteAt(s, i+2, '"') + 1; j <= 0 {
					j = len(s)
				}
			} else {
				j = c.identEnd(i + 2)
			}
			cls := sg.cls
			switch {
			case sg.loose && sp.flags&fCall != 0 && j < len(s) && s[j] == '(':
				cls = NameFunction
			case sg.loose && (hasAt(s, i+1, "struct.") || hasAt(s, i+1, "class.") || hasAt(s, i+1, "union.") || hasAt(s, skipSpace(s, j), "= type")):
				cls = NameClass
			}
			c.emit(j, cls)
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

func plainDocOpen(s string, j int) bool {
	return j < len(s) && (s[j] == '*' || s[j] == '/' && s[j-1] == '*')
}

func blockCls(bp blockPair) Class {
	if bp.cls != Text {
		return bp.cls
	}
	return CommentMultiline
}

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

func (sp *codeSpec) constant(w string) bool {
	if sp == &pythonSpec && len(w) > 1 && w[0] == '_' {
		w = w[1:]
	}
	return allCaps(w)
}

func allCaps(w string) bool {
	if len(w) < 2 || !isUpper(w[0]) {
		return false
	}
	for i := 1; i < len(w); i++ {
		b := w[i]
		if !isUpper(b) && b != '_' && !isDigit(b) {
			return false
		}
	}
	return true
}

func hasWord(list, w string) bool {
	for start := 0; start < len(list); {
		end := start
		for end < len(list) && list[end] != ' ' {
			end++
		}
		if end > start && list[start:end] == w {
			return true
		}
		start = end + 1
	}
	return false
}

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
