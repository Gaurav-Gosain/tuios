package glint

const (
	lo8 = 0x0101010101010101
	hi8 = 0x8080808080808080
	lw8 = 0x7F7F7F7F7F7F7F7F
)

func zeroBytes(v uint64) uint64 {
	return ^(((v & lw8) + lw8) | v | lw8)
}

func eqBytes(v uint64, c byte) uint64 {
	return zeroBytes(v ^ (lo8 * uint64(c)))
}

func rangeBytes(v7 uint64, lo, hi byte) uint64 {
	return (v7 + lo8*uint64(0x80-lo)) &^ (v7 + lo8*uint64(0x7F-hi)) & hi8
}

func load8(s string, i int) uint64 {
	s = s[i : i+8]
	return uint64(s[0]) | uint64(s[1])<<8 | uint64(s[2])<<16 | uint64(s[3])<<24 |
		uint64(s[4])<<32 | uint64(s[5])<<40 | uint64(s[6])<<48 | uint64(s[7])<<56
}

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

func identBytes(v uint64) uint64 {
	v7 := v & lw8
	f := v7 | lo8*0x20
	return ((f+lo8*(0x80-'a'))&^(f+lo8*(0x7F-'z')) | (v7+lo8*(0x80-'0'))&^(v7+lo8*(0x7F-'9')) | ^((v^lo8*'_')&lw8 + lw8) | v) & hi8
}

func wordEnd(s string, i int) int {
	for i+8 <= len(s) {
		m := ^identBytes(load8(s, i)) & hi8
		if m != 0 {
			return i + tz8(m)
		}
		i += 8
	}
	if i < len(s) && len(s) >= 8 {
		sh := uint(8-(len(s)-i)) * 8
		return i + tz8(^identBytes(load8(s, len(s)-8)>>sh)&hi8)
	}
	for i < len(s) && isWord(s[i]) {
		i++
	}
	return i
}
