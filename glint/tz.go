package glint

import "math/bits"

// tz8 returns the index of the lowest byte of m with its high bit set.
func tz8(m uint64) int { return bits.TrailingZeros64(m) >> 3 }
