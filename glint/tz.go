package glint

import "math/bits"

func tz8(m uint64) int { return bits.TrailingZeros64(m) >> 3 }
