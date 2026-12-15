package glint

import (
	"math/bits"
	"os"
	"testing"
	"unsafe"
)

//go:noescape
func classify64(p *byte, lut *[96]byte) (ident, space, hatch uint64)

// nibbleLUT builds the two 16-byte tables for an ASCII byte set: bit h of
// lo[l] is set when byte h<<4|l is in the set, and hi[h] = 1<<h.
func nibbleLUT(in func(b byte) bool) (lo, hi [16]byte) {
	for h := 0; h < 8; h++ {
		hi[h] = 1 << h
		for l := 0; l < 16; l++ {
			if in(byte(h<<4 | l)) {
				lo[l] |= 1 << h
			}
		}
	}
	return
}

var kwOn = true

func protoHatch(c byte) bool { return c == '"' || c == 0x27 || c == '/' || c == 0x60 }

var protoLUT = func() (t [96]byte) {
	a, b := nibbleLUT(func(c byte) bool { return isWord(c) })
	copy(t[0:], a[:])
	copy(t[16:], b[:])
	a, b = nibbleLUT(func(c byte) bool { return c == ' ' || c == 9 })
	copy(t[32:], a[:])
	copy(t[48:], b[:])
	a, b = nibbleLUT(protoHatch)
	copy(t[64:], a[:])
	copy(t[80:], b[:])
	return
}()

// masks64 classifies up to 64 bytes of s from i. It reads a full 64-byte
// window only when that window stays inside one page.
func masks64(s string, i int) (ident, space, hatch uint64, n int) {
	n = min(len(s)-i, 64)
	p := unsafe.Add(unsafe.Pointer(unsafe.StringData(s)), i)
	var buf [64]byte
	if n < 64 && uintptr(p)&4095 > 4096-64 {
		copy(buf[:], s[i:i+n])
		p = unsafe.Pointer(&buf[0])
	}
	ident, space, hatch = classify64((*byte)(p), &protoLUT)
	if n < 64 {
		m := uint64(1)<<n - 1
		ident, space, hatch = ident&m, space&m, hatch&m
	}
	return
}

func TestClassify64(t *testing.T) {
	s := "func (x *T) Name(a, b int) string { return \"q\" + 'c' // x\t\xc3\xa9xyz0123456789`"
	for i := 0; i < len(s); i++ {
		id, sp, ht, n := masks64(s, i)
		for k := 0; k < n; k++ {
			c := s[i+k]
			if (id>>k&1 != 0) != isWord(c) || (sp>>k&1 != 0) != (c == ' ' || c == 9) || (ht>>k&1 != 0) != protoHatch(c) {
				t.Fatalf("i=%d k=%d c=%q id=%v sp=%v ht=%v", i, k, c, id>>k&1, sp>>k&1, ht>>k&1)
			}
		}
	}
}

// BenchmarkFloorAVX2 classifies each line with the AVX2 kernel, walks the
// class runs with trailing zero counts, and probes the keyword table for
// each name run.
func BenchmarkFloorAVX2(b *testing.B) {
	fs, n, size := loadBench(b)
	b.SetBytes(int64(size))
	kw := goSpec.table()
	kwOn = os.Getenv("GLINT_NOKW") == ""
	var out [4096]Token
	acc := 0
	b.ResetTimer()
	for b.Loop() {
		for _, f := range fs {
			for _, line := range f.lines {
				k := 0
				for base := 0; base < len(line); base += 64 {
					id, sp, ht, m := masks64(line, base)
					other := ^(id | sp | ht)
					if m < 64 {
						other &= uint64(1)<<m - 1
					}
					starts := (id &^ (id << 1)) | (sp &^ (sp << 1)) | ht | other
					for starts != 0 {
						t := bits.TrailingZeros64(starts)
						starts &= starts - 1
						end := m
						if starts != 0 {
							end = bits.TrailingZeros64(starts)
						}
						cls := Text
						if id>>t&1 != 0 && kwOn {
							if e, ok := kw.findAt(line, base+t, base+end); ok {
								cls = e.c
							}
						}
						out[k&4095] = tok(base+end, cls)
						k++
					}
				}
				acc += k
			}
		}
	}
	floorSink = uint32(acc)
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(n), "ns/line")
}
