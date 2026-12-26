package common

import (
	"strings"
	"unicode/utf8"

	"tuios.dev/sketch/internal/util"
)

// ScanTokens are the tokens of a lexer built on these rules: a type, the text and the
// byte offset where it starts.
type ScanTokens struct {
	Types  []int
	Texts  []string
	Starts []int
}

// Add records the type, text and starting byte of one token.
//
//go:noinline
func (t *ScanTokens) Add(typ int, text string, start int) {
	t.Types = append(t.Types, typ)
	t.Texts = append(t.Texts, text)
	t.Starts = append(t.Starts, start)
}

// LineEnd is the offset of the next line break at or after `from`, or the end of src.
func LineEnd(src string, from int) int {
	if from >= len(src) {
		return len(src)
	}
	at := strings.IndexByte(src[from:], '\n')
	if at == -1 {
		return len(src)
	}
	return from + at
}

// KeywordAt reports whether `word` is at p. `word` is lowercase ASCII letters; the grammars are case-insensitive.
func KeywordAt(src string, p int, word string) bool {
	for i := 0; i < len(word); i++ {
		c := 32
		if p+i >= 0 && p+i < len(src) {
			c = int(src[p+i]) | 32
		}
		if c != int(word[i]) {
			return false
		}
	}
	return true
}

// ByteAt returns the byte at q, or -1 outside src.
func ByteAt(src string, q int) int {
	if q < 0 || q >= len(src) {
		return -1
	}
	return int(src[q])
}

// RuneAt decodes a rune at byte offset q, or returns -1 outside src.
func RuneAt(src string, q int) rune {
	if q < 0 || q >= len(src) {
		return -1
	}
	if src[q] < utf8.RuneSelf {
		return rune(src[q])
	}
	r, _ := utf8.DecodeRuneInString(src[q:])
	return r
}

// SizeAt returns the byte width at a nonnegative offset, or one at the end.
func SizeAt(src string, q int) int {
	if q >= len(src) || src[q] < utf8.RuneSelf {
		return 1
	}
	_, s := utf8.DecodeRuneInString(src[q:])
	return s
}

// IndexFrom finds sub at or after from, or returns -1.
func IndexFrom(s, sub string, from int) int {
	if from > len(s) {
		return -1
	}
	if from < 0 {
		from = 0
	}
	i := strings.Index(s[from:], sub)
	if i < 0 {
		return -1
	}
	return from + i
}

// LineBreak finds the next JavaScript line terminator, or returns -1.
func LineBreak(src string, from int) int {
	for i := max(from, 0); i < len(src); i++ {
		c := src[i]
		if c == '\n' || c == '\r' {
			return i
		}
		if c == 0xe2 && i+2 < len(src) && src[i+1] == 0x80 && (src[i+2] == 0xa8 || src[i+2] == 0xa9) {
			return i
		}
	}
	return -1
}

// LexerCode returns the code used by grammars that match UTF-16 units.
// They classify supplementary runes as high surrogates and RuneError as 0xfffe.
func LexerCode(src string, q int) rune {
	r := RuneAt(src, q)
	if r == utf8.RuneError {
		return 0xfffe
	}
	if r > 0xffff {
		return 0xd800
	}
	return r
}

// SpaceAt returns the byte width of the whitespace at q, or zero.
func SpaceAt(src string, q int) int {
	if q < 0 || q >= len(src) {
		return 0
	}
	r, size := utf8.DecodeRuneInString(src[q:])
	if util.IsSpace(r) {
		return size
	}
	return 0
}

// SkipSpace returns the first offset at or after q that is not whitespace.
func SkipSpace(src string, q int) int {
	for {
		size := SpaceAt(src, q)
		if size == 0 {
			return q
		}
		q += size
	}
}

// SkipTrivia skips comments and whitespace. Stops at a line break that starts a token, which is a NEWLINE.
// Jison compiles `\%%` to `%`, so a single `%` starts a comment.
func SkipTrivia(src string, from int) int {
	n := len(src)
	p := from
	for p < n {
		c := RuneAt(src, p)
		if c == 37 && RuneAt(src, p+1) != 123 {
			p = LineEnd(src, p)
		} else if c == 10 {
			return p
		} else if util.IsSpace(c) {
			p = SkipSpace(src, p)
		} else if c == 35 {
			p = LineEnd(src, p)
		} else {
			return p
		}
	}
	return p
}

// Accessibility lexes an accTitle or accDescr statement at `p` and returns where it ends, or `p` if there is none.
// The token types acc_title, acc_title_value, acc_descr, acc_descr_value and
// acc_descr_multiline_value must be numbered consecutively from `first`.
func Accessibility(src string, p int, out *ScanTokens, first int) int {
	descr := KeywordAt(src, p, "accdescr")
	if !descr && !KeywordAt(src, p, "acctitle") {
		return p
	}
	n := len(src)
	q := SkipSpace(src, p+8)
	c := RuneAt(src, q)
	emit := func(typ, s, e int) {
		out.Add(typ, src[s:e], s)
	}
	if c == 58 {
		q = SkipSpace(src, q+1)
		end := LineEnd(src, q)
		if descr {
			emit(first+2, p, q)
			emit(first+3, q, end)
		} else {
			emit(first, p, q)
			emit(first+1, q, end)
		}
		return end
	}
	if !descr || c != 123 {
		return p
	}
	q = SkipSpace(src, q+1)
	for RuneAt(src, q) != 125 {
		end := n
		if at := strings.IndexByte(src[q:], '}'); at != -1 {
			end = q + at
		}
		emit(first+4, q, end)
		if q == n {
			return n
		}
		q = end
	}
	return q + 1
}

// LexerState tracks nested lexer states. Each grammar starts in state zero.
type LexerState struct {
	Current int
	stack   []int
}

// Push saves the current state and enters next.
func (s *LexerState) Push(next int) {
	s.stack = append(s.stack, s.Current)
	s.Current = next
}

// Pop restores the previous state if one exists.
func (s *LexerState) Pop() {
	if n := len(s.stack); n > 0 {
		s.Current = s.stack[n-1]
		s.stack = s.stack[:n-1]
	}
}
