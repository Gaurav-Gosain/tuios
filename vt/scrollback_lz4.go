package vt

import (
	"encoding/binary"
	"math/bits"
	"sync"
)

const (
	lz4HashLog   = 11
	lz4HashSize  = 1 << lz4HashLog
	lz4HashShift = 32 - lz4HashLog
	lz4HashMult  = 2654435761
	lz4MinMatch  = 4
	lz4LastLit   = 5
	lz4MFLimit   = 12
	lz4MaxOffset = 65535
	lz4SkipShift = 6
)

var lz4ScratchPool = sync.Pool{
	New: func() any { return new([]byte) },
}

func lz4Compress(src []byte) []byte {
	srcLen := len(src)
	if srcLen < lz4MFLimit+1 {
		return nil
	}
	maxOut := srcLen - srcLen/8
	sp := lz4ScratchPool.Get().(*[]byte)
	need := maxOut + 64
	dst := *sp
	if cap(dst) < need {
		dst = make([]byte, need)
	} else {
		dst = dst[:need]
	}
	defer func() {
		if cap(dst) <= 1<<20 {
			*sp = dst[:0]
			lz4ScratchPool.Put(sp)
		}
	}()
	_ = src[srcLen-1]
	_ = dst[need-1]
	var table [lz4HashSize]uint32
	mfLimit := uint(srcLen - lz4MFLimit)
	matchLimit := uint(srcLen - lz4LastLit)
	anchor := uint(0)
	ip := uint(1)
	dp := 0
	for ip < mfLimit {
		var match uint
		searchMiss := uint(1 << lz4SkipShift)
		for {
			v := binary.LittleEndian.Uint32(src[ip:])
			h := (v * lz4HashMult) >> lz4HashShift
			cand := uint(table[h])
			table[h] = uint32(ip)
			if cand < ip && ip-cand <= lz4MaxOffset && binary.LittleEndian.Uint32(src[cand:]) == v {
				match = cand
				break
			}
			next := ip + (searchMiss >> lz4SkipShift)
			if next >= mfLimit {
				ip = mfLimit
				break
			}
			ip = next
			searchMiss++
		}
		if ip >= mfLimit {
			break
		}
		for ip > anchor && match > 0 && src[ip-1] == src[match-1] {
			ip--
			match--
		}
		litLen := int(ip - anchor)
		off := uint16(ip - match)
		mStart := ip
		ip += lz4MinMatch
		match += lz4MinMatch
		for ip+32 <= matchLimit {
			a := src[ip:]
			b := src[match:]
			_ = a[31]
			_ = b[31]
			if d := binary.LittleEndian.Uint64(a[0:]) ^ binary.LittleEndian.Uint64(b[0:]); d != 0 {
				ip += uint(bits.TrailingZeros64(d) >> 3)
				goto matched
			}
			if d := binary.LittleEndian.Uint64(a[8:]) ^ binary.LittleEndian.Uint64(b[8:]); d != 0 {
				ip += 8 + uint(bits.TrailingZeros64(d)>>3)
				goto matched
			}
			if d := binary.LittleEndian.Uint64(a[16:]) ^ binary.LittleEndian.Uint64(b[16:]); d != 0 {
				ip += 16 + uint(bits.TrailingZeros64(d)>>3)
				goto matched
			}
			if d := binary.LittleEndian.Uint64(a[24:]) ^ binary.LittleEndian.Uint64(b[24:]); d != 0 {
				ip += 24 + uint(bits.TrailingZeros64(d)>>3)
				goto matched
			}
			ip += 32
			match += 32
		}
		for ip+8 <= matchLimit {
			diff := binary.LittleEndian.Uint64(src[ip:]) ^ binary.LittleEndian.Uint64(src[match:])
			if diff != 0 {
				ip += uint(bits.TrailingZeros64(diff) >> 3)
				goto matched
			}
			ip += 8
			match += 8
		}
		for ip < matchLimit && src[ip] == src[match] {
			ip++
			match++
		}
	matched:
		matchLen := int(ip - mStart - lz4MinMatch)
		if dp+litLen+(litLen>>7)+(matchLen>>7)+8 >= maxOut && dp+1+litLen+litLen/255+3+matchLen/255+1 >= maxOut {
			return nil
		}
		var tok byte
		if litLen >= 15 {
			tok = 0xF0
		} else {
			tok = byte(litLen << 4)
		}
		if matchLen >= 15 {
			tok |= 0x0F
		} else {
			tok |= byte(matchLen)
		}
		dst[dp] = tok
		dp++
		if litLen >= 15 {
			for rem := litLen - 15; ; rem -= 255 {
				if rem >= 255 {
					dst[dp] = 255
					dp++
				} else {
					dst[dp] = byte(rem)
					dp++
					break
				}
			}
		}
		if litLen > 0 {
			if litLen <= 8 {
				binary.LittleEndian.PutUint64(dst[dp:], binary.LittleEndian.Uint64(src[anchor:]))
				dp += litLen
			} else if litLen <= 16 {
				binary.LittleEndian.PutUint64(dst[dp:], binary.LittleEndian.Uint64(src[anchor:]))
				binary.LittleEndian.PutUint64(dst[dp+8:], binary.LittleEndian.Uint64(src[anchor+8:]))
				dp += litLen
			} else {
				dp += copy(dst[dp:], src[anchor:anchor+uint(litLen)])
			}
		}
		binary.LittleEndian.PutUint16(dst[dp:], off)
		dp += 2
		if matchLen >= 15 {
			for rem := matchLen - 15; ; rem -= 255 {
				if rem >= 255 {
					dst[dp] = 255
					dp++
				} else {
					dst[dp] = byte(rem)
					dp++
					break
				}
			}
		}
		if dp >= maxOut {
			return nil
		}
		anchor = ip
		if ip < mfLimit {
			h := (binary.LittleEndian.Uint32(src[ip-2:]) * lz4HashMult) >> lz4HashShift
			table[h] = uint32(ip - 2)
		}
	}
	lastLit := srcLen - int(anchor)
	if dp+1+lastLit+lastLit/255+1 >= maxOut {
		return nil
	}
	var tok byte
	if lastLit >= 15 {
		tok = 0xF0
	} else {
		tok = byte(lastLit << 4)
	}
	dst[dp] = tok
	dp++
	if lastLit >= 15 {
		for rem := lastLit - 15; ; rem -= 255 {
			if rem >= 255 {
				dst[dp] = 255
				dp++
			} else {
				dst[dp] = byte(rem)
				dp++
				break
			}
		}
	}
	dp += copy(dst[dp:], src[anchor:])
	if dp >= maxOut {
		return nil
	}
	out := make([]byte, dp)
	copy(out, dst[:dp])
	return out
}

func lz4Decompress(dst, src []byte, rawLen int) []byte {
	if cap(dst) < rawLen {
		dst = make([]byte, rawLen)
	} else {
		dst = dst[:rawLen]
	}
	sp := 0
	dp := 0
	for sp < len(src) {
		tok := src[sp]
		sp++
		litLen := int(tok >> 4)
		if litLen == 15 {
			for sp < len(src) {
				b := int(src[sp])
				sp++
				litLen += b
				if b != 255 {
					break
				}
			}
		}
		if sp+litLen > len(src) {
			break
		}
		if dp+litLen > len(dst) {
			dst = append(dst[:dp], src[sp:sp+litLen]...)
			dp += litLen
		} else if litLen <= 8 && sp+8 <= len(src) && dp+8 <= len(dst) {
			binary.LittleEndian.PutUint64(dst[dp:], binary.LittleEndian.Uint64(src[sp:]))
			dp += litLen
		} else {
			copy(dst[dp:dp+litLen], src[sp:sp+litLen])
			dp += litLen
		}
		sp += litLen
		if sp >= len(src) {
			break
		}
		if sp+2 > len(src) {
			break
		}
		off := int(src[sp]) | int(src[sp+1])<<8
		sp += 2
		if off <= 0 || off > dp {
			break
		}
		matchLen := int(tok&0x0F) + lz4MinMatch
		if tok&0x0F == 15 {
			for sp < len(src) {
				b := int(src[sp])
				sp++
				matchLen += b
				if b != 255 {
					break
				}
			}
		}
		start := dp - off
		if dp+matchLen > len(dst) {
			grow := make([]byte, dp+matchLen)
			copy(grow, dst[:dp])
			dst = grow
		}
		if off >= 8 && dp+matchLen+8 <= len(dst) {
			end := dp + matchLen
			for dp < end {
				binary.LittleEndian.PutUint64(dst[dp:], binary.LittleEndian.Uint64(dst[start:]))
				dp += 8
				start += 8
			}
			dp = end
		} else if off >= matchLen {
			copy(dst[dp:dp+matchLen], dst[start:start+matchLen])
			dp += matchLen
		} else if off == 1 {
			v := dst[start]
			end := dp + matchLen
			for ; dp < end; dp++ {
				dst[dp] = v
			}
		} else {
			end := dp + matchLen
			for dp < end {
				n := copy(dst[dp:end], dst[start:dp])
				dp += n
			}
		}
	}
	return dst[:dp]
}
