package invisible

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// OneLine makes text of another machine safe to show on a terminal. Each
// control character and line break becomes a space, and the characters Rune
// reports go away. It returns s itself when nothing has to change. Use it
// where the text comes in from the wire.
func OneLine(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case unicode.IsControl(r), r == 0x2028, r == 0x2029:
			return ' '
		case Rune(r):
			return -1
		}
		return r
	}, s)
}

// NoControl makes text of another machine safe to print and keeps it usable as
// a name: each control character and each character that reorders the text
// becomes a space, and joiners and variation selectors stay. With lines, tabs
// and line feeds stay too. It returns s itself when nothing has to change.
func NoControl(s string, lines bool) string {
	return strings.Map(func(r rune) rune {
		switch {
		case lines && (r == '\n' || r == '\t'):
			return r
		case unicode.IsControl(r), r == 0x2028, r == 0x2029, r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
			return ' '
		}
		return r
	}, s)
}

// Logf returns a logf that writes each entry with OneLine, for a log that can
// hold text of another machine.
func Logf(logf func(string, ...any)) func(string, ...any) {
	return func(format string, args ...any) {
		logf("%s", OneLine(fmt.Sprintf(format, args...)))
	}
}

// JSON returns raw with each control character and each character Rune reports
// written as a JSON escape, so JSON of another machine is safe to print and
// keeps its meaning. Tabs and line feeds stay.
func JSON(raw []byte) string {
	s := string(raw)
	bad := func(r rune) bool {
		return r != '\n' && r != '\t' && (unicode.IsControl(r) || Rune(r) || r == 0x2028 || r == 0x2029)
	}
	if !strings.ContainsFunc(s, bad) && utf8.ValidString(s) {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case !bad(r):
			b.WriteRune(r)
		case r > 0xffff:
			hi, lo := utf16.EncodeRune(r)
			fmt.Fprintf(&b, "\\u%04x\\u%04x", hi, lo)
		default:
			fmt.Fprintf(&b, "\\u%04x", r)
		}
	}
	return b.String()
}
