package common

import (
	"strings"
	"unicode/utf8"

	"tuios.dev/sketch/internal/js"
)

func matchAccDescrHead(src string, at int) (int, bool) {
	q := blanks(src, at)
	if !strings.HasPrefix(src[q:], "accDescr") {
		return -1, false
	}
	q += len("accDescr")
	if r := blanks(src, q); byteAt(src, r) == ':' {
		return toCommentOrLineEnd(src, r+1), false
	}
	for q < len(src) {
		c, size := utf8.DecodeRuneInString(src[q:])
		if !js.IsSpace(c) {
			break
		}
		q += size
	}
	if byteAt(src, q) != '{' {
		return -1, false
	}
	return q + 1, true
}

func accDescrScanner() Scanner {
	unclosed := false
	return func(src string, at int) int {
		end, braced := matchAccDescrHead(src, at)
		if end < 0 {
			return -1
		}
		if !braced {
			return end
		}
		if unclosed {
			return -1
		}
		close := strings.IndexByte(src[end:], '}')
		unclosed = close == -1
		if close < 0 {
			return -1
		}
		return end + close + 1
	}
}

// AccDescr is the common accDescr terminal for grammars where lexing goes on after an `accDescr {` that never
// closes, because `accDescr` is also a name there. Each one would otherwise read to the end of the text.
// An empty name stands for pele's default, ACC_DESCR.
func AccDescr(name string) *TokenType {
	if name == "" {
		name = "ACC_DESCR"
	}
	return &TokenType{Name: name, Scanner: accDescrScanner, First: ACC_DESCR.First, Hidden: ACC_DESCR.Hidden}
}

// DedentDescription removes JavaScript whitespace after each newline in an accessibility description.
func DedentDescription(text string) string {
	var out strings.Builder
	for {
		i := strings.IndexByte(text, '\n')
		if i < 0 {
			break
		}
		out.WriteString(text[:i+1])
		text = js.TrimStart(text[i+1:])
	}
	if out.Len() == 0 {
		return text
	}
	out.WriteString(text)
	return out.String()
}
