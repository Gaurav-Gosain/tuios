package behavior

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// Invisible reports whether r is a character that shows nothing but can
// change what a reader of the text sees or what a program does with it: tag
// characters, bidi controls, zero-width spaces and invisible operators.
func Invisible(r rune) bool {
	switch {
	case r >= 0xe0000 && r <= 0xe007f:
		return true
	case r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069, r == 0x200e, r == 0x200f, r == 0x061c:
		return true
	case r == 0x200b, r == 0x2060, r == 0xfeff, r == 0x180e:
		return true
	case r >= 0x2061 && r <= 0x2064:
		return true
	}
	return false
}

func hasInvisible(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return strings.IndexFunc(s[i:], Invisible) >= 0
		}
	}
	return false
}

func stripInvisible(s string) (string, int) {
	if !hasInvisible(s) {
		return s, 0
	}
	n := 0
	out := strings.Map(func(r rune) rune {
		if Invisible(r) {
			n++
			return -1
		}
		return r
	}, s)
	return out, n
}

// StripInvisible removes invisible characters from the text and from the
// text of its chips, as one undo step, and returns how many it removed.
// When it removed any, Notice says how many, so the person reads the text
// again before it goes.
func (e *TextEdit) StripInvisible() int {
	found := hasInvisible(e.text)
	for i := 0; !found && i < len(e.text); {
		r, s := utf8.DecodeRuneInString(e.text[i:])
		if isChip(r) && hasInvisible(e.chips[r-chipBase].Text) {
			found = true
		}
		i += s
	}
	if !found {
		return 0
	}
	var b strings.Builder
	total := 0
	for i := 0; i < len(e.text); {
		r, s := utf8.DecodeRuneInString(e.text[i:])
		switch {
		case isChip(r):
			c := e.chips[r-chipBase]
			if t, n := stripInvisible(c.Text); n > 0 {
				total += n
				c.Text = t
				r = e.addChip(c)
			}
			b.WriteRune(r)
		case Invisible(r):
			total++
		default:
			b.WriteString(e.text[i : i+s])
		}
		i += s
	}
	caret := e.caret
	e.replace(0, len(e.text), b.String(), min(caret, b.Len()), false)
	chars := "characters"
	if total == 1 {
		chars = "character"
	}
	e.notice = "Removed " + strconv.Itoa(total) + " invisible " + chars + ". Read the text and send it again."
	return total
}
