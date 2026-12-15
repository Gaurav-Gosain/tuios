package glint

// SWAR: eight bytes of a line in one uint64, tested at once.

const (
	lo8 = 0x0101010101010101
	hi8 = 0x8080808080808080
	lw8 = 0x7F7F7F7F7F7F7F7F
)

// zeroBytes sets the high bit of each byte of v that is zero, exactly.
func zeroBytes(v uint64) uint64 {
	return ^(((v & lw8) + lw8) | v | lw8)
}

// eqBytes sets the high bit of each byte of v equal to c.
func eqBytes(v uint64, c byte) uint64 {
	return zeroBytes(v ^ (lo8 * uint64(c)))
}

// rangeBytes sets the high bit of each byte of v, an ASCII byte, in [lo, hi].
// Each byte of v7 is at most 0x7F, so no sum carries into the next byte.
func rangeBytes(v7 uint64, lo, hi byte) uint64 {
	return (v7 + lo8*uint64(0x80-lo)) &^ (v7 + lo8*uint64(0x7F-hi)) & hi8
}

func load8(s string, i int) uint64 {
	s = s[i : i+8]
	return uint64(s[0]) | uint64(s[1])<<8 | uint64(s[2])<<16 | uint64(s[3])<<24 |
		uint64(s[4])<<32 | uint64(s[5])<<40 | uint64(s[6])<<48 | uint64(s[7])<<56
}

// spaceEnd returns the first index at or after i that is not a space or a
// tab.
func spaceEnd(s string, i int) int {
	for i+8 <= len(s) {
		v := load8(s, i)
		m := ^(eqBytes(v, ' ') | eqBytes(v, '\t')) & hi8
		if m != 0 {
			return i + tz8(m)
		}
		i += 8
	}
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return i
}

// identBytes sets the high bit of each byte of v that may be in an
// identifier: a letter, a digit, _ or a byte of a multibyte rune.
func identBytes(v uint64) uint64 {
	v7 := v & lw8
	f := v7 | lo8*0x20
	return ((f+lo8*(0x80-'a'))&^(f+lo8*(0x7F-'z')) | (v7+lo8*(0x80-'0'))&^(v7+lo8*(0x7F-'9')) | ^((v^lo8*'_')&lw8 + lw8) | v) & hi8
}

// wordEnd returns the end of the run of identifier bytes (letters, digits,
// _, non-ASCII) that starts at i.
func wordEnd(s string, i int) int {
	for i+8 <= len(s) {
		m := ^identBytes(load8(s, i)) & hi8
		if m != 0 {
			return i + tz8(m)
		}
		i += 8
	}
	if i < len(s) && len(s) >= 8 {
		// One overlapping load; the zero bytes shifted in stop the run.
		sh := uint(8-(len(s)-i)) * 8
		return i + tz8(^identBytes(load8(s, len(s)-8)>>sh)&hi8)
	}
	for i < len(s) && isWord(s[i]) {
		i++
	}
	return i
}
