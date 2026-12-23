package vt

import (
	"encoding/binary"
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
	dst := (*sp)[:0]
	if cap(dst) < maxOut+16 {
		dst = make([]byte, 0, maxOut+16)
	}
	defer func() {
		if cap(dst) <= 1<<20 {
			*sp = dst[:0]
			lz4ScratchPool.Put(sp)
		}
	}()
	var table [lz4HashSize]uint32
	mfLimit := srcLen - lz4MFLimit
	matchLimit := srcLen - lz4LastLit
	anchor := 0
	ip := 1
	for ip < mfLimit {
		var match int
		step := 1
		searchMiss := 1 << lz4SkipShift
		for {
			h := (binary.LittleEndian.Uint32(src[ip:]) * lz4HashMult) >> lz4HashShift
			cand := int(table[h])
			table[h] = uint32(ip)
			if cand < ip && ip-cand <= lz4MaxOffset && binary.LittleEndian.Uint32(src[cand:]) == binary.LittleEndian.Uint32(src[ip:]) {
				match = cand
				break
			}
			next := ip + step
			if next >= mfLimit {
				ip = mfLimit
				break
			}
			ip = next
			searchMiss++
			step = searchMiss >> lz4SkipShift
		}
		if ip >= mfLimit {
			break
		}
		for ip > anchor && match > 0 && src[ip-1] == src[match-1] {
			ip--
			match--
		}
		litLen := ip - anchor
		off := uint16(ip - match)
		mStart := ip
		ip += lz4MinMatch
		match += lz4MinMatch
		for ip+8 <= matchLimit && binary.LittleEndian.Uint64(src[ip:]) == binary.LittleEndian.Uint64(src[match:]) {
			ip += 8
			match += 8
		}
		for ip < matchLimit && src[ip] == src[match] {
			ip++
			match++
		}
		matchLen := ip - mStart - lz4MinMatch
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
		dst = append(dst, tok)
		if litLen >= 15 {
			for rem := litLen - 15; ; rem -= 255 {
				if rem >= 255 {
					dst = append(dst, 255)
				} else {
					dst = append(dst, byte(rem))
					break
				}
			}
		}
		dst = append(dst, src[anchor:anchor+litLen]...)
		dst = append(dst, byte(off), byte(off>>8))
		if matchLen >= 15 {
			for rem := matchLen - 15; ; rem -= 255 {
				if rem >= 255 {
					dst = append(dst, 255)
				} else {
					dst = append(dst, byte(rem))
					break
				}
			}
		}
		if len(dst) >= maxOut {
			return nil
		}
		anchor = ip
		if ip < mfLimit {
			h := (binary.LittleEndian.Uint32(src[ip-2:]) * lz4HashMult) >> lz4HashShift
			table[h] = uint32(ip - 2)
		}
	}
	lastLit := srcLen - anchor
	var tok byte
	if lastLit >= 15 {
		tok = 0xF0
	} else {
		tok = byte(lastLit << 4)
	}
	dst = append(dst, tok)
	if lastLit >= 15 {
		for rem := lastLit - 15; ; rem -= 255 {
			if rem >= 255 {
				dst = append(dst, 255)
			} else {
				dst = append(dst, byte(rem))
				break
			}
		}
	}
	dst = append(dst, src[anchor:]...)
	if len(dst) >= maxOut {
		return nil
	}
	out := make([]byte, len(dst))
	copy(out, dst)
	return out
}

func lz4Decompress(dst, src []byte, rawLen int) []byte {
	if cap(dst) < rawLen {
		dst = make([]byte, 0, rawLen)
	} else {
		dst = dst[:0]
	}
	sp := 0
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
		dst = append(dst, src[sp:sp+litLen]...)
		sp += litLen
		if sp >= len(src) {
			break
		}
		if sp+2 > len(src) {
			break
		}
		off := int(src[sp]) | int(src[sp+1])<<8
		sp += 2
		if off <= 0 || off > len(dst) {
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
		start := len(dst) - off
		if off >= matchLen {
			dst = append(dst, dst[start:start+matchLen]...)
		} else {
			for i := range matchLen {
				dst = append(dst, dst[start+i])
			}
		}
	}
	return dst
}
