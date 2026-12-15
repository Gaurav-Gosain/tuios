package glint

import "testing"

// A prototype of a table driven lexer for the C family, to measure the
// cost of the architecture: one class load and one transition load per
// byte, and a branch free token write.

const (
	dcOther = iota
	dcIdent
	dcDigit
	dcSpace
	dcDQ
	dcSQ
	dcBack
	dcSlash
	dcStar
	dcOp
	dcCount
)

const (
	dsPunct = iota // after punctuation or at the start
	dsIdent
	dsNum
	dsSpace
	dsStr
	dsStrEsc
	dsChr
	dsChrEsc
	dsSlash
	dsLine
	dsBlock
	dsBlockStar
	dsOp
	dsStrEnd
	dsCount
)

var dfaClass [256]uint8
var dfaNext [dsCount * 16]uint8 // bit 7: the byte starts a new token

func init() {
	for c := 0; c < 256; c++ {
		b := byte(c)
		switch {
		case isWord(b) && !isDigit(b):
			dfaClass[c] = dcIdent
		case isDigit(b):
			dfaClass[c] = dcDigit
		case isSpace(b):
			dfaClass[c] = dcSpace
		case b == '"':
			dfaClass[c] = dcDQ
		case b == '\'':
			dfaClass[c] = dcSQ
		case b == '\\':
			dfaClass[c] = dcBack
		case b == '/':
			dfaClass[c] = dcSlash
		case b == '*':
			dfaClass[c] = dcStar
		case b == '+' || b == '-' || b == '=' || b == '<' || b == '>' || b == '!' || b == '&' || b == '|' || b == '^' || b == '%':
			dfaClass[c] = dcOp
		}
	}
	const nw = 0x80
	set := func(s, c int, n uint8) { dfaNext[s*16+c] = n }
	// From any code state, a byte starts the state of its class.
	code := []int{dsPunct, dsIdent, dsNum, dsSpace, dsOp, dsStrEnd}
	for _, s := range code {
		set(s, dcOther, nw|dsPunct)
		set(s, dcIdent, nw|dsIdent)
		set(s, dcDigit, nw|dsNum)
		set(s, dcSpace, nw|dsSpace)
		set(s, dcDQ, nw|dsStr)
		set(s, dcSQ, nw|dsChr)
		set(s, dcBack, nw|dsPunct)
		set(s, dcSlash, nw|dsSlash)
		set(s, dcStar, nw|dsOp)
		set(s, dcOp, nw|dsOp)
	}
	set(dsIdent, dcIdent, dsIdent)
	set(dsIdent, dcDigit, dsIdent)
	set(dsNum, dcDigit, dsNum)
	set(dsNum, dcIdent, dsNum)
	set(dsSpace, dcSpace, dsSpace)
	set(dsOp, dcOp, dsOp)
	for c := 0; c < dcCount; c++ {
		set(dsStr, c, dsStr)
		set(dsStrEsc, c, dsStr)
		set(dsChr, c, dsChr)
		set(dsChrEsc, c, dsChr)
		set(dsLine, c, dsLine)
		set(dsBlock, c, dsBlock)
		set(dsBlockStar, c, dsBlock)
		set(dsSlash, c, dfaNext[dsPunct*16+c])
	}
	set(dsStr, dcBack, dsStrEsc)
	set(dsStr, dcDQ, dsStrEnd)
	set(dsChr, dcBack, dsChrEsc)
	set(dsChr, dcSQ, dsStrEnd)
	set(dsSlash, dcSlash, dsLine)
	set(dsSlash, dcStar, dsBlock)
	set(dsBlock, dcStar, dsBlockStar)
	set(dsBlockStar, dcStar, dsBlockStar)
	set(dsBlockStar, dcSlash, dsStrEnd)
}

// dfaLine lexes one line from state st into toks and returns the end state.
// Each byte writes a token slot; the count moves only where a token starts.
func dfaLine(st uint8, s string, toks []Token) (uint8, int) {
	n := 0
	toks = toks[:len(s)+1]
	for i := 0; i < len(s); i++ {
		nx := dfaNext[int(st)*16+int(dfaClass[s[i]])]
		toks[n] = tok(i, Class(st))
		n += int(nx >> 7)
		st = nx & 0x7F
	}
	toks[n] = tok(len(s), Class(st))
	return st, n + 1
}

// BenchmarkFloorDFA2 adds stage 2: a keyword probe for each name token.
func BenchmarkFloorDFA2(b *testing.B) {
	fs, n, size := loadBench(b)
	b.SetBytes(int64(size))
	toks := make([]Token, 1<<16)
	kw := goSpec.table()
	acc := 0
	b.ResetTimer()
	for b.Loop() {
		for _, f := range fs {
			var st uint8
			for _, line := range f.lines {
				var k int
				st, k = dfaLine(st, line, toks)
				start := 0
				for t := 0; t < k; t++ {
					end := toks[t].End()
					if toks[t].Class() == dsIdent {
						if e, ok := kw.findAt(line, start, end); ok {
							acc += int(e.c)
						}
					}
					start = end
				}
				acc += k
				if st == dsLine || st == dsStrEnd || st == dsSlash {
					st = dsPunct
				}
			}
		}
	}
	floorSink = uint32(acc)
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(n), "ns/line")
}

func BenchmarkFloorDFA(b *testing.B) {
	fs, n, size := loadBench(b)
	b.SetBytes(int64(size))
	toks := make([]Token, 1<<16)
	acc := 0
	b.ResetTimer()
	for b.Loop() {
		for _, f := range fs {
			var st uint8
			for _, line := range f.lines {
				var k int
				st, k = dfaLine(st, line, toks)
				acc += k
				if st == dsLine || st == dsStrEnd || st == dsSlash {
					st = dsPunct
				}
			}
		}
	}
	floorSink = uint32(acc)
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(n), "ns/line")
}
