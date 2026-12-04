package frame

// MaxVarintLen is the longest varint a 64-bit value needs.
const MaxVarintLen = 10

func varintLen(v uint64) int {
	n := 1
	for v >= 0x80 {
		v >>= 7
		n++
	}
	return n
}

func appendVarint(b []byte, v uint64) []byte {
	for v >= 0x80 {
		b = append(b, byte(v)|0x80)
		v >>= 7
	}
	return append(b, byte(v))
}

func readVarint(b []byte) (v uint64, n int, err error) {
	var shift uint
	for i, c := range b {
		if i == MaxVarintLen-1 && c > 1 {
			return 0, 0, ErrVarint
		}
		v |= uint64(c&0x7f) << shift
		if c < 0x80 {
			if c == 0 && i > 0 {
				return 0, 0, ErrVarint
			}
			return v, i + 1, nil
		}
		shift += 7
	}
	return 0, 0, nil
}
