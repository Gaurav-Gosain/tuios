package cellstr

import (
	"iter"
	"strings"
	"unicode/utf8"
)

// fitTail returns the tail to use for a cut to n cells and its width. A tail
// wider than n is dropped.
func fitTail(tail string, n int) (string, int) {
	if tail == "" {
		return "", 0
	}
	tw := Width(tail)
	if tw > n {
		return "", 0
	}
	return tail, tw
}

// scanTo walks s from byte i at column pos and returns the byte index of the
// first printable token that would end past limit, with the column there. It
// returns len(s) when every token fits.
func scanTo(s string, i, pos, limit int) (int, int, int) {
	last := i
	for i < len(s) {
		if j := asciiEnd(s, i); j > i {
			if pos+(j-i) > limit {
				if e := i + (limit - pos); e > i {
					return e, limit, e - 1
				}
				return i, pos, last
			}
			pos += j - i
			i = j
			last = j - 1
			continue
		}
		switch c := s[i]; {
		case c == 0x1b:
			last = i
			i += csiFast(s, i)
		case c < 0x20 || c == 0x7f:
			last = i
			i++
		default:
			n, w := cluster(s[i:])
			if pos+w > limit {
				return i, pos, last
			}
			last = i
			pos += w
			i += n
		}
	}
	return len(s), pos, last
}

// appendEscapes appends every terminated escape sequence in s to b and drops
// the rest. A sequence without a terminator would read differently next to
// the other kept sequences, so it goes too.
func appendEscapes(b *strings.Builder, s string) {
	for {
		k := strings.IndexByte(s, 0x1b)
		if k < 0 {
			return
		}
		n := escScan(s, k)
		if n > 0 {
			b.WriteString(s[k : k+n])
		} else {
			n = -n
		}
		s = s[k+n:]
	}
}

func escapesLen(s string) int {
	t := 0
	for {
		k := strings.IndexByte(s, 0x1b)
		if k < 0 {
			return t
		}
		n := escScan(s, k)
		if n > 0 {
			t += n
		} else {
			n = -n
		}
		s = s[k+n:]
	}
}

// skipTo walks s from byte i at column pos and returns the byte index of the
// first printable token that starts at or after column skip. A wide character
// that straddles skip is skipped.
func skipTo(s string, i, pos, skip int) int {
	for i < len(s) && pos < skip {
		if j := asciiEnd(s, i); j > i {
			if pos+(j-i) >= skip {
				return i + skip - pos
			}
			pos += j - i
			i = j
			continue
		}
		switch c := s[i]; {
		case c == 0x1b:
			i += escLen(s, i)
		case c < 0x20 || c == 0x7f:
			i++
		default:
			n, w := cluster(s[i:])
			pos += w
			i += n
		}
	}
	return i
}

// Cut returns s cut to at most n cells. When s is wider than n, the cut text
// ends with tail, and tail counts toward the n cells. A tail wider than n is
// dropped. The escape sequences after the cut stay in the result, so a
// colour reset or a hyperlink close still runs. Control bytes after the cut
// are dropped. A wide character that does not fit is left out, so the result
// can be one cell narrower than n. Cut returns s itself when it fits, and
// allocates nothing then.
func Cut(s string, n int, tail string) string {
	out, _ := CutMeasured(s, n, tail)
	return out
}

// CutMeasured is Cut that also returns the width of the result.
func CutMeasured(s string, n int, tail string) (string, int) {
	if n <= 0 {
		return "", 0
	}
	tail, tw := fitTail(tail, n)
	cut, cw, last := scanTo(s, 0, 0, n-tw)
	if cut == len(s) {
		return s, cw
	}
	if end, w, _ := scanTo(s, cut, cw, n); end == len(s) {
		return s, w
	}
	var b strings.Builder
	rest := s[cut:]
	b.Grow(cut + len(tail) + escapesLen(rest))
	b.WriteString(s[:cut])
	b.WriteString(tail)
	appendEscapes(&b, rest)
	out := b.String()
	lo, hi := min(max(cut-4, 0), last), min(cut+4, len(s))
	if PrintableASCII(tail) < len(tail) || hasHigh(s[lo:hi]) {
		// A tail that starts with a combining mark or a variation selector
		// joins the last cluster and can change its width. Invalid UTF-8
		// measures by the bytes around it, and those change at the cut.
		// In valid UTF-8, width adds up at token starts, so only the last
		// token before the cut and what follows it are measured again.
		var w int
		if utf8.ValidString(s[lo:hi]) && utf8.ValidString(tail) {
			w = cw - Width(s[last:cut]) + Width(out[last:])
		} else {
			w = Width(out)
		}
		if w > n && n-tw > 0 {
			return CutMeasured(s[:cut], n-1, tail)
		}
		return out, w
	}
	return out, cw + tw
}

func hasHigh(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return true
		}
	}
	return false
}

// CutLeft returns s with cells dropped from the start so that at most n
// cells are left. When s is wider than n, head starts the result and counts
// toward the n cells. A head wider than n is dropped. The escape sequences
// from the dropped part stay at the start, so the kept text keeps its colour.
// A wide character that straddles the cut is dropped.
func CutLeft(s string, n int, head string) string {
	if n <= 0 {
		return ""
	}
	total := Width(s)
	if total <= n {
		return s
	}
	head, hw := fitTail(head, n)
	skip := total - (n - hw)
	i := skipTo(s, 0, 0, skip)
	var b strings.Builder
	drop := s[:i]
	b.Grow(escapesLen(drop) + len(head) + len(s) - i)
	appendEscapes(&b, drop)
	b.WriteString(head)
	b.WriteString(s[i:])
	return b.String()
}

// CutMiddle returns s cut to at most n cells by dropping cells from the
// middle and putting mid in their place. The left part gets the extra cell
// when the kept cells are odd. A mid wider than n is dropped. Escape
// sequences from the dropped part stay after mid.
func CutMiddle(s string, n int, mid string) string {
	if n <= 0 {
		return ""
	}
	total := Width(s)
	if total <= n {
		return s
	}
	mid, mw := fitTail(mid, n)
	keep := n - mw
	left := (keep + 1) / 2
	right := keep - left
	a, apos, _ := scanTo(s, 0, 0, left)
	i := skipTo(s, a, apos, total-right)
	var b strings.Builder
	drop := s[a:i]
	b.Grow(a + len(mid) + escapesLen(drop) + len(s) - i)
	b.WriteString(s[:a])
	b.WriteString(mid)
	appendEscapes(&b, drop)
	b.WriteString(s[i:])
	return b.String()
}

// Runes returns s cut to at most n runes. It counts code points, not cells,
// and does not know escape sequences. It is for byte budgets such as log
// lines, never for layout.
func Runes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	i := 0
	for pos := range s {
		if i == n {
			return s[:pos]
		}
		i++
	}
	return s
}

// Graphemes returns the printable grapheme clusters of s with their widths.
// It skips escape sequences and control bytes.
func Graphemes(s string) iter.Seq2[string, int] {
	return func(yield func(string, int) bool) {
		for i := 0; i < len(s); {
			if j := asciiEnd(s, i); j > i {
				for ; i < j; i++ {
					if !yield(s[i:i+1], 1) {
						return
					}
				}
				continue
			}
			switch c := s[i]; {
			case c == 0x1b:
				i += escLen(s, i)
			case c < 0x20 || c == 0x7f:
				i++
			default:
				n, w := cluster(s[i:])
				if !yield(s[i:i+n], w) {
					return
				}
				i += n
			}
		}
	}
}

// Strip returns s without escape sequences and control bytes.
func Strip(s string) string {
	if strings.IndexByte(s, 0x1b) < 0 && !hasControl(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		switch c := s[i]; {
		case c == 0x1b:
			i += escLen(s, i)
		case c < 0x20 || c == 0x7f:
			i++
		default:
			j := i + 1
			for j < len(s) && s[j] != 0x1b && (s[j] >= 0x20 && s[j] != 0x7f) {
				j++
			}
			b.WriteString(s[i:j])
			i = j
		}
	}
	return b.String()
}

func hasControl(s string) bool {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c < 0x20 || c == 0x7f {
			return true
		}
	}
	return false
}
