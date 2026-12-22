package tea

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/draw"
	"image/png"
	"math"
)

const (
	kittyNoisyPixels = 1 << 16
	kittyNoisyBits   = 5
	kittyStep        = 3
)

type pixels interface{ RGBA() *image.RGBA }

func rgbaOf(img image.Image) *image.RGBA {
	if p, ok := img.(pixels); ok {
		return p.RGBA()
	}
	b := img.Bounds()
	if m, ok := img.(*image.RGBA); ok && b.Min == (image.Point{}) {
		return m
	}
	out := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(out, out.Rect, img, b.Min, draw.Src)
	return out
}

func encodeKitty(img image.Image, size image.Point) []byte {
	src := rgbaOf(img)
	if src == nil || src.Rect.Empty() {
		return nil
	}
	src = shrink(src, size)
	data := encodePNG(src)
	return base64.StdEncoding.AppendEncode(make([]byte, 0, base64.StdEncoding.EncodedLen(len(data))), data)
}

func shrink(src *image.RGBA, size image.Point) *image.RGBA {
	sw, sh := src.Rect.Dx(), src.Rect.Dy()
	if size.X >= sw && size.Y >= sh {
		return src
	}
	dst := image.NewRGBA(image.Rect(0, 0, size.X, size.Y))
	type span struct {
		from int
		w    []float32
	}
	spans := make([]span, size.X)
	fx, fy := float64(sw)/float64(size.X), float64(sh)/float64(size.Y)
	weigh := func(i int, f float64, n int) span {
		a, b := float64(i)*f, min(float64(i+1)*f, float64(n))
		s := span{from: int(a)}
		for j := s.from; j < n && float64(j) < b; j++ {
			s.w = append(s.w, float32((min(float64(j+1), b)-max(float64(j), a))/(b-a)))
		}
		return s
	}
	for x := range spans {
		spans[x] = weigh(x, fx, sw)
	}
	row, sum := make([]float32, size.X*4), make([]float32, size.X*4)
	held := -1
	for y := range size.Y {
		clear(sum)
		v := weigh(y, fy, sh)
		for j, wy := range v.w {
			if at := v.from + j; at != held {
				held = at
				line := src.Pix[src.PixOffset(src.Rect.Min.X, src.Rect.Min.Y+at):]
				for x, s := range spans {
					var r, g, b, a float32
					px := line[s.from*4 : (s.from+len(s.w))*4]
					for i, w := range s.w {
						q := px[i*4 : i*4+4 : i*4+4]
						r += w * float32(q[0])
						g += w * float32(q[1])
						b += w * float32(q[2])
						a += w * float32(q[3])
					}
					o := row[x*4 : x*4+4 : x*4+4]
					o[0], o[1], o[2], o[3] = r, g, b, a
				}
			}
			for i, c := range row {
				sum[i] += wy * c
			}
		}
		out := dst.Pix[y*dst.Stride:][:size.X*4]
		for i, c := range sum {
			out[i] = uint8(min(c+0.5, 255))
		}
	}
	return dst
}

func encodePNG(img *image.RGBA) []byte {
	opaque := img.Opaque()
	if img.Rect.Dx()*img.Rect.Dy() >= kittyNoisyPixels && residualBits(img) > kittyNoisyBits {
		return encodeNoisy(img, opaque)
	}
	var out image.Image = img
	if !opaque {
		out = straightAlpha(img)
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, out)
	return buf.Bytes()
}

func straightAlpha(img *image.RGBA) *image.NRGBA {
	n := image.NewNRGBA(image.Rect(0, 0, img.Rect.Dx(), img.Rect.Dy()))
	for y := range n.Rect.Dy() {
		row := n.Pix[y*n.Stride:][:n.Rect.Dx()*4]
		copy(row, img.Pix[img.PixOffset(img.Rect.Min.X, img.Rect.Min.Y+y):])
		for i := 3; i < len(row); i += 4 {
			if a := int(row[i]); a != 0 && a != 255 {
				for c := i - 3; c < i; c++ {
					row[c] = uint8(min((int(row[c])*255+a/2)/a, 255))
				}
			}
		}
	}
	return n
}

func residualBits(img *image.RGBA) float64 {
	var count [256]int
	n := 0
	for y := range img.Rect.Dy() {
		row := img.Pix[img.PixOffset(img.Rect.Min.X, img.Rect.Min.Y+y):][:img.Rect.Dx()*4]
		for i := 5; i < len(row); i += 4 {
			if row[i+2] == 0 {
				continue
			}
			count[row[i]-row[i-4]]++
			n++
		}
	}
	bits := 0.0
	for _, c := range count {
		if c > 0 {
			p := float64(c) / float64(n)
			bits -= p * math.Log2(p)
		}
	}
	return bits
}

func encodeNoisy(img *image.RGBA, opaque bool) []byte {
	const q = 2*kittyStep + 1
	w, h := img.Rect.Dx(), img.Rect.Dy()
	n, kind, pix, stride := 3, byte(2), img.Pix[img.PixOffset(img.Rect.Min.X, img.Rect.Min.Y):], img.Stride
	if !opaque {
		s := straightAlpha(img)
		n, kind, pix, stride = 4, 6, s.Pix, s.Stride
	}
	var idat bytes.Buffer
	z := zlib.NewWriter(&idat)
	above, line, row := make([]byte, w*n), make([]byte, w*n), make([]byte, w*n+1)
	row[0] = 3
	for y := range h {
		src := pix[y*stride:]
		for i := range line {
			guess := int(above[i])
			if i >= n {
				guess += int(line[i-n])
			}
			guess /= 2
			v := int(src[i/n*4+i%n])
			got := v
			switch {
			case i%n == 3:
			case src[i/n*4+3] == 0:
				got = guess
			default:
				d := v - guess
				if d >= 0 {
					d = (d + kittyStep) / q * q
				} else {
					d = -((kittyStep - d) / q * q)
				}
				if near := guess + d; near >= 0 && near <= 255 {
					got = near
				}
			}
			line[i], row[i+1] = byte(got), byte(got-guess)
		}
		_, _ = z.Write(row)
		above, line = line, above
	}
	_ = z.Close()
	out := []byte("\x89PNG\r\n\x1a\n")
	chunk := func(name string, data []byte) {
		out = binary.BigEndian.AppendUint32(out, uint32(len(data)))
		start := len(out)
		out = append(append(out, name...), data...)
		out = binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(out[start:]))
	}
	head := binary.BigEndian.AppendUint32(nil, uint32(w))
	head = binary.BigEndian.AppendUint32(head, uint32(h))
	chunk("IHDR", append(head, 8, kind, 0, 0, 0))
	chunk("IDAT", idat.Bytes())
	chunk("IEND", nil)
	return out
}
