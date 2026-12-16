package bench

// Layout experiments for DESIGN.md: each benchmark measures one choice of the
// cell buffer on a 207x55 screen, the arch study's full-frame size.

import (
	"bytes"
	"hash/maphash"
	"testing"
	"unicode/utf8"
	"unsafe"
)

const lw, lh = 207, 55

type aosCell struct {
	r     uint32
	style uint16
	w     uint8
	flags uint8
}

type soaBuf struct {
	r     []uint32
	style []uint16
	w     []uint8
	flags []uint8
}

func fillText(i int) rune {
	const text = "the quick brown fox jumps over the lazy dog 日本語のテキスト ─│┼ "
	rs := []rune(text)
	return rs[i%len(rs)]
}

func makeAoS() []aosCell {
	c := make([]aosCell, lw*lh)
	for i := range c {
		c[i] = aosCell{r: uint32(fillText(i)), style: uint16(i % 40), w: 1}
	}
	return c
}

// BenchmarkRowCompare: how to find changed rows.
func BenchmarkRowCompare(b *testing.B) {
	a, c := makeAoS(), makeAoS()
	c[len(c)-1].r = 'X'
	b.Run("aos-struct-loop", func(b *testing.B) {
		for b.Loop() {
			n := 0
			for y := range lh {
				ra, rc := a[y*lw:(y+1)*lw], c[y*lw:(y+1)*lw]
				for x := range ra {
					if ra[x] != rc[x] {
						n++
						break
					}
				}
			}
			_ = n
		}
	})
	b.Run("aos-memequal", func(b *testing.B) {
		for b.Loop() {
			n := 0
			for y := range lh {
				ra, rc := a[y*lw:(y+1)*lw], c[y*lw:(y+1)*lw]
				ba := unsafe.Slice((*byte)(unsafe.Pointer(&ra[0])), len(ra)*8)
				bc := unsafe.Slice((*byte)(unsafe.Pointer(&rc[0])), len(rc)*8)
				if !bytes.Equal(ba, bc) {
					n++
				}
			}
			_ = n
		}
	})
	sa := soaBuf{make([]uint32, lw*lh), make([]uint16, lw*lh), make([]uint8, lw*lh), make([]uint8, lw*lh)}
	sc := soaBuf{make([]uint32, lw*lh), make([]uint16, lw*lh), make([]uint8, lw*lh), make([]uint8, lw*lh)}
	for i := range a {
		sa.r[i], sa.style[i], sa.w[i] = a[i].r, a[i].style, a[i].w
		sc.r[i], sc.style[i], sc.w[i] = c[i].r, c[i].style, c[i].w
	}
	b.Run("soa-memequal", func(b *testing.B) {
		for b.Loop() {
			n := 0
			for y := range lh {
				lo, hi := y*lw, (y+1)*lw
				ra := unsafe.Slice((*byte)(unsafe.Pointer(&sa.r[lo])), (hi-lo)*4)
				rc := unsafe.Slice((*byte)(unsafe.Pointer(&sc.r[lo])), (hi-lo)*4)
				sa2 := unsafe.Slice((*byte)(unsafe.Pointer(&sa.style[lo])), (hi-lo)*2)
				sc2 := unsafe.Slice((*byte)(unsafe.Pointer(&sc.style[lo])), (hi-lo)*2)
				if !bytes.Equal(ra, rc) || !bytes.Equal(sa2, sc2) || !bytes.Equal(sa.w[lo:hi], sc.w[lo:hi]) || !bytes.Equal(sa.flags[lo:hi], sc.flags[lo:hi]) {
					n++
				}
			}
			_ = n
		}
	})
}

// BenchmarkBlit: copy a 120x40 window into the frame.
func BenchmarkBlit(b *testing.B) {
	src, dst := makeAoS(), make([]aosCell, lw*lh)
	b.Run("aos-copy-rows", func(b *testing.B) {
		for b.Loop() {
			for y := range 40 {
				copy(dst[(y+5)*lw+10:(y+5)*lw+130], src[y*lw:y*lw+120])
			}
		}
	})
	b.Run("aos-copy-rows-remap", func(b *testing.B) {
		remap := make([]uint16, 1<<16)
		for i := range remap {
			remap[i] = uint16(i + 1)
		}
		for b.Loop() {
			for y := range 40 {
				d := dst[(y+5)*lw+10 : (y+5)*lw+130]
				for x, c := range src[y*lw : y*lw+120] {
					c.style = remap[c.style]
					d[x] = c
				}
			}
		}
	})
}

// BenchmarkEmitContent: write the text of a full screen, rune per cell
// against UTF-8 bytes kept in the cell.
func BenchmarkEmitContent(b *testing.B) {
	a := makeAoS()
	inline := make([][4]byte, len(a))
	ilen := make([]uint8, len(a))
	for i, c := range a {
		n := utf8.EncodeRune(inline[i][:], rune(c.r))
		ilen[i] = uint8(n)
	}
	out := make([]byte, 0, 64<<10)
	b.Run("rune-append", func(b *testing.B) {
		for b.Loop() {
			out = out[:0]
			for _, c := range a {
				if c.r < utf8.RuneSelf {
					out = append(out, byte(c.r))
				} else {
					out = utf8.AppendRune(out, rune(c.r))
				}
			}
		}
		b.ReportMetric(float64(len(out)), "bytes")
	})
	b.Run("inline-utf8", func(b *testing.B) {
		for b.Loop() {
			out = out[:0]
			for i := range inline {
				out = append(out, inline[i][:ilen[i]]...)
			}
		}
	})
}

// BenchmarkRowHash: hash every row for scroll detection.
func BenchmarkRowHash(b *testing.B) {
	a := makeAoS()
	seed := maphash.MakeSeed()
	b.Run("maphash-bytes", func(b *testing.B) {
		for b.Loop() {
			for y := range lh {
				r := a[y*lw : (y+1)*lw]
				_ = maphash.Bytes(seed, unsafe.Slice((*byte)(unsafe.Pointer(&r[0])), len(r)*8))
			}
		}
	})
	b.Run("mul-xor-words", func(b *testing.B) {
		for b.Loop() {
			for y := range lh {
				r := a[y*lw : (y+1)*lw]
				w := unsafe.Slice((*uint64)(unsafe.Pointer(&r[0])), len(r))
				h := uint64(14695981039346656037)
				for _, v := range w {
					h = (h ^ v) * 1099511628211
				}
				_ = h
			}
		}
	})
}
