// Package wire is the runtime of the code that trpgen generates: the
// protobuf wire format, read and written without allocation.
//
// The generated code calls these functions. A program uses the generated
// message types, not this package.
//
// The decoder follows the official Go protobuf runtime on every input: it
// accepts and rejects the same bytes, skips unknown fields (and known fields
// of the wrong wire type) the same way, and validates UTF-8 in string
// fields. It drops unknown fields instead of keeping them.
package wire

import (
	"errors"
	"math"
	"math/bits"
)

// Wire types.
const (
	VarintType     = 0
	Fixed64Type    = 1
	BytesType      = 2
	StartGroupType = 3
	EndGroupType   = 4
	Fixed32Type    = 5
)

// MaxFieldNumber is the largest valid field number.
const MaxFieldNumber = 1<<29 - 1

// Decode errors.
var (
	ErrTruncated   = errors.New("trp/wire: message is truncated")
	ErrOverflow    = errors.New("trp/wire: varint overflows 64 bits")
	ErrFieldNumber = errors.New("trp/wire: invalid field number")
	ErrWireType    = errors.New("trp/wire: invalid wire type")
	ErrGroup       = errors.New("trp/wire: mismatched group")
	ErrUTF8        = errors.New("trp/wire: string field holds invalid UTF-8")
	ErrDepth       = errors.New("trp/wire: groups nest too deep")
)

// SizeVarint returns the length of the varint of v.
func SizeVarint(v uint64) int { return int(9*uint32(bits.Len64(v))+64) / 64 }

// SizeTag returns the length of the tag of field num.
func SizeTag(num int) int { return SizeVarint(uint64(num) << 3) }

// SizeBytes returns the length of a length-delimited value of n bytes,
// without the tag.
func SizeBytes(n int) int { return SizeVarint(uint64(n)) + n }

// AppendVarint appends the varint of v.
func AppendVarint(b []byte, v uint64) []byte {
	for v >= 0x80 {
		b = append(b, byte(v)|0x80)
		v >>= 7
	}
	return append(b, byte(v))
}

// AppendTag appends the tag of field num with wire type typ.
func AppendTag(b []byte, num int, typ int) []byte {
	return AppendVarint(b, uint64(num)<<3|uint64(typ))
}

// AppendFixed32 appends v little-endian.
func AppendFixed32(b []byte, v uint32) []byte {
	return append(b, byte(v), byte(v>>8), byte(v>>16), byte(v>>24))
}

// AppendFixed64 appends v little-endian.
func AppendFixed64(b []byte, v uint64) []byte {
	return append(b, byte(v), byte(v>>8), byte(v>>16), byte(v>>24), byte(v>>32), byte(v>>40), byte(v>>48), byte(v>>56))
}

// AppendString appends the length of s and s.
func AppendString(b []byte, s string) []byte {
	return append(AppendVarint(b, uint64(len(s))), s...)
}

// AppendBytes appends the length of s and s.
func AppendBytes(b []byte, s []byte) []byte {
	return append(AppendVarint(b, uint64(len(s))), s...)
}

// FinishLen writes the length of the bytes after b[at] into the one byte
// reserved at b[at]. When the length needs more than one byte, it moves the
// body to make room. The generated code reserves the byte before it appends
// a nested message, so a message is written in one pass.
func FinishLen(b []byte, at int) []byte {
	n := len(b) - at - 1
	if n < 0x80 {
		b[at] = byte(n)
		return b
	}
	k := SizeVarint(uint64(n))
	for range k - 1 {
		b = append(b, 0)
	}
	copy(b[at+k:], b[at+1:at+1+n])
	AppendVarint(b[at:at], uint64(n))
	return b
}

// EncodeZigZag maps a signed value to an unsigned one for sint fields.
func EncodeZigZag(v int64) uint64 { return uint64(v<<1) ^ uint64(v>>63) }

// DecodeZigZag reverses EncodeZigZag.
func DecodeZigZag(v uint64) int64 { return int64(v>>1) ^ -int64(v&1) }

// Bool returns 1 for true and 0 for false.
func Bool(v bool) uint64 {
	if v {
		return 1
	}
	return 0
}

// Float32Bits returns the bits of v and whether proto3 writes the field: it
// skips +0 only.
func Float32Bits(v float32) (uint32, bool) {
	u := math.Float32bits(v)
	return u, u != 0
}

// Float64Bits returns the bits of v and whether proto3 writes the field.
func Float64Bits(v float64) (uint64, bool) {
	u := math.Float64bits(v)
	return u, u != 0
}

// ConsumeVarint decodes a varint at the start of b. It returns the value and
// its length, or a negative length for an error: -1 truncated, -2 overflow.
func ConsumeVarint(b []byte) (uint64, int) {
	var v uint64
	for i := 0; i < len(b) && i < 10; i++ {
		c := b[i]
		if i == 9 && c > 1 {
			return 0, -2
		}
		v |= uint64(c&0x7f) << (7 * i)
		if c < 0x80 {
			return v, i + 1
		}
	}
	if len(b) >= 10 {
		return 0, -2
	}
	return 0, -1
}

// Err returns the error of a negative length from a Consume function.
func Err(n int) error {
	switch n {
	case -2:
		return ErrOverflow
	case -3:
		return ErrFieldNumber
	case -4:
		return ErrWireType
	case -5:
		return ErrGroup
	case -6:
		return ErrDepth
	}
	return ErrTruncated
}

// ConsumeTag decodes a field tag. It returns the field number, the wire type
// and the tag length, or a negative length for an error.
func ConsumeTag(b []byte) (num int, typ int, n int) {
	v, n := ConsumeVarint(b)
	if n < 0 {
		return 0, 0, n
	}
	if v>>3 > MaxFieldNumber || v>>3 == 0 {
		return 0, 0, -3
	}
	return int(v >> 3), int(v & 7), n
}

// ConsumeBytes decodes a length-delimited value. It returns the value and
// the bytes consumed, or a negative length for an error.
func ConsumeBytes(b []byte) ([]byte, int) {
	l, n := ConsumeVarint(b)
	if n < 0 {
		return nil, n
	}
	if l > uint64(len(b)-n) {
		return nil, -1
	}
	end := n + int(l)
	return b[n:end:end], end
}

// ConsumeFixed32 decodes a little-endian 32-bit value.
func ConsumeFixed32(b []byte) (uint32, int) {
	if len(b) < 4 {
		return 0, -1
	}
	return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24, 4
}

// ConsumeFixed64 decodes a little-endian 64-bit value.
func ConsumeFixed64(b []byte) (uint64, int) {
	if len(b) < 8 {
		return 0, -1
	}
	lo, _ := ConsumeFixed32(b)
	hi, _ := ConsumeFixed32(b[4:])
	return uint64(lo) | uint64(hi)<<32, 8
}

const maxGroupDepth = 10000

// SkipField skips the value of a field of number num and wire type typ, the
// tag already consumed. It returns the bytes consumed, or a negative length
// for an error.
func SkipField(b []byte, num int, typ int) int {
	return skip(b, num, typ, 0)
}

func skip(b []byte, num int, typ int, depth int) int {
	switch typ {
	case VarintType:
		_, n := ConsumeVarint(b)
		return n
	case Fixed64Type:
		if len(b) < 8 {
			return -1
		}
		return 8
	case Fixed32Type:
		if len(b) < 4 {
			return -1
		}
		return 4
	case BytesType:
		_, n := ConsumeBytes(b)
		return n
	case StartGroupType:
		if depth >= maxGroupDepth {
			return -6
		}
		total := 0
		for {
			gnum, gtyp, n := ConsumeTag(b[total:])
			if n < 0 {
				return n
			}
			total += n
			if gtyp == EndGroupType {
				if gnum != num {
					return -5
				}
				return total
			}
			m := skip(b[total:], gnum, gtyp, depth+1)
			if m < 0 {
				return m
			}
			total += m
		}
	case EndGroupType:
		return -5
	}
	return -4
}

// Next extends s by one element and returns a pointer to it. It reuses the
// spare capacity of s, so the element keeps the buffers of the value that was
// there before. The caller resets the element.
func Next[T any](s []T) ([]T, *T) {
	if len(s) < cap(s) {
		s = s[:len(s)+1]
	} else {
		var zero T
		s = append(s, zero)
	}
	return s, &s[len(s)-1]
}
