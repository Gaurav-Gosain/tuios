package oneline

import "unicode/utf8"

// KeepEnd returns the last limit bytes of s, from the start of a character,
// and how many characters it left out before them.
func KeepEnd(s string, limit int) (string, int) {
	if len(s) <= limit {
		return s, 0
	}
	i := len(s) - limit
	for i < len(s) && !utf8.RuneStart(s[i]) {
		i++
	}
	return s[i:], utf8.RuneCountInString(s[:i])
}
