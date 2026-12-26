package kit

import (
	"image"
	"image/color"
	"sync"
	"unicode/utf8"

	xdraw "golang.org/x/image/draw"

	"tuios.dev/cell"
	"tuios.dev/shot/mosaic"
	"tuios.dev/ui/token"
)

// Blocks is the set of block glyphs a picture draws with on a host that
// shows cells only.
type Blocks uint8

const (
	// BlocksQuadrant splits a cell into 2 by 2 pixels. Every font with the
	// block elements has the glyphs.
	BlocksQuadrant Blocks = iota
	// BlocksHalf splits a cell into an upper and a lower pixel.
	BlocksHalf
	// BlocksSextant splits a cell into 2 by 3 pixels. It needs a font with
	// the Unicode 13 sextants.
	BlocksSextant
)

func (b Blocks) kind() mosaic.Kind {
	switch b {
	case BlocksHalf:
		return mosaic.Half
	case BlocksSextant:
		return mosaic.Sextant
	}
	return mosaic.Quadrant
}

const (
	samplesX = 4
	samplesY = 8
)

type mosaicKey struct {
	cols, rows int
	src        image.Rectangle
	blocks     Blocks
	depth      token.Depth
	ground     token.RGB
	groundBg   cell.Color
}

const maxMosaicStyles = 1 << 16

type mosaicFrame struct {
	styles        []cell.Style
	runes         []uint32
	idx           []uint16
	overflow      bool
	overflowStyle cell.Style
}

type mosaicCache struct {
	key     mosaicKey
	frames  []mosaicFrame
	built   []bool
	encoded int
}

type cellsKey struct {
	tab      *cell.Table
	gen      uint32
	groundID uint16
}

type cellsCache struct {
	key    cellsKey
	frames [][]cell.Cell
	valid  []bool
	idMap  []uint16
}

type shrinkScratch struct {
	sums   []uint32
	counts []uint32
	xs     []int
	scaled *image.RGBA
	pix    []uint16
}

var shrinkPool = sync.Pool{New: func() any { return &shrinkScratch{} }}

func encodeMosaic(img image.Image, src image.Rectangle, cols, rows int, blocks Blocks, depth token.Depth, ground token.RGB, groundBg cell.Color) mosaicFrame {
	pw, ph := cols*samplesX, rows*samplesY
	sc := shrinkPool.Get().(*shrinkScratch)
	defer shrinkPool.Put(sc)
	if sc.scaled == nil || sc.scaled.Rect.Dx() != pw || sc.scaled.Rect.Dy() != ph {
		sc.scaled = image.NewRGBA(image.Rect(0, 0, pw, ph))
	}
	scaled := sc.scaled
	if src.Dx() >= 2*pw && src.Dy() >= 2*ph {
		boxShrink(scaled, img, src, sc)
	} else {
		xdraw.BiLinear.Scale(scaled, scaled.Bounds(), img, src, xdraw.Src, nil)
	}
	g := color.RGBA{ground.R, ground.G, ground.B, 255}
	colors := mosaic.TrueColor
	switch depth {
	case token.Color256:
		colors = mosaic.XTerm256
	case token.Color16, token.NoColor:
		colors = mosaic.ANSI16
	}
	mc := mosaic.Encode(indexRGBA(scaled, g, sc), samplesX, samplesY, rows, cols, blocks.kind(), colors)
	n := len(mc)
	runes := make([]uint32, n)
	idx := make([]uint16, n)
	styles := make([]cell.Style, 2, min(n+2, 256))
	ids := make(map[cell.Style]uint16, min(n, 256))
	var lastSt cell.Style
	var lastID uint16
	hasLast := false
	overflow := false
	var overflowStyle cell.Style
	for i, c := range mc {
		if c.Clear {
			runes[i] = ' '
			idx[i] = 0
			continue
		}
		st := cell.Style{Fg: cellColor(c.Fg, c.FgIndex, colors), Bg: cellColor(c.Bg, c.BgIndex, colors)}
		if c.Bg.A == 0 {
			st.Bg = groundBg
		}
		if c.Fg.A == 0 {
			st.Fg = groundBg
		}
		var sid uint16
		if hasLast && st == lastSt {
			sid = lastID
		} else if existing, ok := ids[st]; ok {
			sid = existing
			lastSt, lastID, hasLast = st, sid, true
		} else if len(styles) >= maxMosaicStyles {
			sid = 1
			if !overflow {
				overflow = true
				overflowStyle = st
			}
		} else {
			sid = uint16(len(styles)) // #nosec G115 -- below 65536.
			styles = append(styles, st)
			ids[st] = sid
			lastSt, lastID, hasLast = st, sid, true
		}
		idx[i] = sid
		runes[i] = glyphRune(c.Glyph)
	}
	return mosaicFrame{styles: styles, runes: runes, idx: idx, overflow: overflow, overflowStyle: overflowStyle}
}

func internMosaic(dst []cell.Cell, idMap []uint16, mf *mosaicFrame, tab *cell.Table, groundID uint16) ([]cell.Cell, []uint16) {
	if cap(idMap) < len(mf.styles) {
		idMap = make([]uint16, len(mf.styles))
	} else {
		idMap = idMap[:len(mf.styles)]
	}
	idMap[0] = groundID
	idMap[1] = 0
	for i := 2; i < len(mf.styles); i++ {
		idMap[i] = tab.Style(mf.styles[i])
	}
	if mf.overflow {
		_ = tab.Style(mf.overflowStyle)
	}
	n := len(mf.runes)
	if cap(dst) < n {
		dst = make([]cell.Cell, n)
	} else {
		dst = dst[:n]
	}
	runes, idx := mf.runes, mf.idx
	for i := range dst {
		dst[i] = cell.Cell{Rune: runes[i], Style: idMap[idx[i]], Width: 1}
	}
	return dst, idMap
}

func glyphRune(g string) uint32 {
	if g == "" {
		return ' '
	}
	if len(g) == 1 && g[0] < utf8.RuneSelf {
		return uint32(g[0])
	}
	r, _ := utf8.DecodeRuneInString(g)
	return uint32(r)
}

func cellColor(c color.RGBA, idx uint8, colors mosaic.Colors) cell.Color {
	switch colors {
	case mosaic.ANSI16:
		return cell.ANSI(idx)
	case mosaic.XTerm256:
		return cell.Index(xtermIndex(c))
	}
	return cell.RGB(c.R, c.G, c.B)
}

func xtermIndex(c color.RGBA) uint8 {
	cube := func(v uint8) (int, bool) {
		levels := [6]uint8{0, 95, 135, 175, 215, 255}
		for i, l := range levels {
			if l == v {
				return i, true
			}
		}
		return 0, false
	}
	r, okR := cube(c.R)
	g, okG := cube(c.G)
	b, okB := cube(c.B)
	if okR && okG && okB {
		return uint8(16 + 36*r + 6*g + b) // #nosec G115 -- at most 231.
	}
	if c.R == c.G && c.G == c.B && c.R >= 8 {
		return uint8(232 + min(23, (int(c.R)-8)/10)) // #nosec G115 -- at most 255.
	}
	return 16
}

func indexRGBA(img *image.RGBA, ground color.RGBA, sc *shrinkScratch) mosaic.Indexed {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	npix := w * h
	if cap(sc.pix) < npix {
		sc.pix = make([]uint16, npix)
	}
	out := mosaic.Indexed{Width: w, Height: h, Pix: sc.pix[:npix]}
	pix := img.Pix
	gr, gg, gb := uint16(ground.R), uint16(ground.G), uint16(ground.B)
	for mask := uint8(0xff); ; mask <<= 1 {
		seen := make(map[color.RGBA]uint16, min(npix, 1024))
		out.Palette = out.Palette[:0]
		full := false
		var lastC color.RGBA
		var lastN uint16
		hasLast := false
		for i := range out.Pix {
			o := i * 4
			a := pix[o+3]
			if a < 128 {
				out.Pix[i] = 0
				continue
			}
			var c color.RGBA
			if a == 255 {
				c = color.RGBA{pix[o] & mask, pix[o+1] & mask, pix[o+2] & mask, 255}
			} else {
				inv := uint16(255 - a)
				c = color.RGBA{
					uint8(uint16(pix[o])+gr*inv/255) & mask,   // #nosec G115 -- premultiplied, so at most 255.
					uint8(uint16(pix[o+1])+gg*inv/255) & mask, // #nosec G115 -- premultiplied, so at most 255.
					uint8(uint16(pix[o+2])+gb*inv/255) & mask, // #nosec G115 -- premultiplied, so at most 255.
					255,
				}
			}
			if hasLast && c == lastC {
				out.Pix[i] = lastN
				continue
			}
			n, ok := seen[c]
			if !ok {
				if len(out.Palette) == 0xffff {
					full = true
					break
				}
				out.Palette = append(out.Palette, c)
				n = uint16(len(out.Palette)) // #nosec G115 -- below 65536.
				seen[c] = n
			}
			lastC, lastN, hasLast = c, n, true
			out.Pix[i] = n
		}
		if !full {
			return out
		}
	}
}

func boxShrink(dst *image.RGBA, img image.Image, src image.Rectangle, sc *shrinkScratch) {
	src = src.Add(img.Bounds().Min)
	dw, dh := dst.Rect.Dx(), dst.Rect.Dy()
	sw, sh := src.Dx(), src.Dy()
	if cap(sc.sums) < dw*4 {
		sc.sums = make([]uint32, dw*4)
	}
	if cap(sc.counts) < dw {
		sc.counts = make([]uint32, dw)
	}
	if cap(sc.xs) < sw {
		sc.xs = make([]int, sw)
	}
	sums := sc.sums[:dw*4]
	counts := sc.counts[:dw]
	xs := sc.xs[:sw]
	for x := range sw {
		xs[x] = x * dw / sw
	}
	switch m := img.(type) {
	case *image.YCbCr:
		boxShrinkYCbCr(dst, m, src, dw, dh, sw, sh, sums, counts, xs)
	case *image.RGBA:
		boxShrinkRGBA(dst, m, src, dw, dh, sw, sh, sums, counts, xs)
	case *image.NRGBA:
		boxShrinkNRGBA(dst, m, src, dw, dh, sw, sh, sums, counts, xs)
	default:
		boxShrinkGeneric(dst, img, src, dw, dh, sw, sh, sums, counts, xs)
	}
}

func writeShrinkRow(dst *image.RGBA, dy, dw int, sums, counts []uint32) {
	row := dst.Pix[dy*dst.Stride : dy*dst.Stride+dw*4]
	for x := range dw {
		n := max(counts[x], 1)
		o := x * 4
		row[o] = uint8(sums[o] / n)     // #nosec G115 -- a mean of bytes.
		row[o+1] = uint8(sums[o+1] / n) // #nosec G115 -- a mean of bytes.
		row[o+2] = uint8(sums[o+2] / n) // #nosec G115 -- a mean of bytes.
		row[o+3] = uint8(sums[o+3] / n) // #nosec G115 -- a mean of bytes.
	}
}

func boxShrinkYCbCr(dst *image.RGBA, ycc *image.YCbCr, src image.Rectangle, dw, dh, sw, sh int, sums, counts []uint32, xs []int) {
	var hShift, vShift uint
	fastSub := true
	switch ycc.SubsampleRatio {
	case image.YCbCrSubsampleRatio444:
		hShift, vShift = 0, 0
	case image.YCbCrSubsampleRatio422:
		hShift, vShift = 1, 0
	case image.YCbCrSubsampleRatio420:
		hShift, vShift = 1, 1
	case image.YCbCrSubsampleRatio440:
		hShift, vShift = 0, 1
	default:
		fastSub = false
	}
	y0 := 0
	for dy := range dh {
		y1 := (dy + 1) * sh / dh
		clear(sums)
		clear(counts)
		for y := y0; y < y1; y++ {
			sy := src.Min.Y + y
			yBase := ycc.YOffset(src.Min.X, sy)
			yRow := ycc.Y[yBase : yBase+sw]
			if fastSub && src.Min.X >= 0 && ycc.Rect.Min.X >= 0 && sy >= 0 && ycc.Rect.Min.Y >= 0 {
				cRowBase := (sy>>vShift-ycc.Rect.Min.Y>>vShift)*ycc.CStride - ycc.Rect.Min.X>>hShift
				for x := range sw {
					ci := cRowBase + (src.Min.X+x)>>hShift
					rr, gg, bb := color.YCbCrToRGB(yRow[x], ycc.Cb[ci], ycc.Cr[ci])
					i := xs[x]
					o := i * 4
					sums[o] += uint32(rr)
					sums[o+1] += uint32(gg)
					sums[o+2] += uint32(bb)
					sums[o+3] += 255
					counts[i]++
				}
			} else {
				for x := range sw {
					sx := src.Min.X + x
					ci := ycc.COffset(sx, sy)
					rr, gg, bb := color.YCbCrToRGB(yRow[x], ycc.Cb[ci], ycc.Cr[ci])
					i := xs[x]
					o := i * 4
					sums[o] += uint32(rr)
					sums[o+1] += uint32(gg)
					sums[o+2] += uint32(bb)
					sums[o+3] += 255
					counts[i]++
				}
			}
		}
		y0 = y1
		writeShrinkRow(dst, dy, dw, sums, counts)
	}
}

func boxShrinkRGBA(dst *image.RGBA, rgba *image.RGBA, src image.Rectangle, dw, dh, sw, sh int, sums, counts []uint32, xs []int) {
	y0 := 0
	for dy := range dh {
		y1 := (dy + 1) * sh / dh
		clear(sums)
		clear(counts)
		for y := y0; y < y1; y++ {
			off := rgba.PixOffset(src.Min.X, src.Min.Y+y)
			p := rgba.Pix[off : off+sw*4]
			for x := range sw {
				q := x * 4
				i := xs[x]
				o := i * 4
				sums[o] += uint32(p[q])
				sums[o+1] += uint32(p[q+1])
				sums[o+2] += uint32(p[q+2])
				sums[o+3] += uint32(p[q+3])
				counts[i]++
			}
		}
		y0 = y1
		writeShrinkRow(dst, dy, dw, sums, counts)
	}
}

func boxShrinkNRGBA(dst *image.RGBA, nrgba *image.NRGBA, src image.Rectangle, dw, dh, sw, sh int, sums, counts []uint32, xs []int) {
	y0 := 0
	for dy := range dh {
		y1 := (dy + 1) * sh / dh
		clear(sums)
		clear(counts)
		for y := y0; y < y1; y++ {
			off := nrgba.PixOffset(src.Min.X, src.Min.Y+y)
			p := nrgba.Pix[off : off+sw*4]
			for x := range sw {
				q := x * 4
				a := uint32(p[q+3])
				i := xs[x]
				o := i * 4
				sums[o] += uint32(p[q]) * a / 255
				sums[o+1] += uint32(p[q+1]) * a / 255
				sums[o+2] += uint32(p[q+2]) * a / 255
				sums[o+3] += a
				counts[i]++
			}
		}
		y0 = y1
		writeShrinkRow(dst, dy, dw, sums, counts)
	}
}

func boxShrinkGeneric(dst *image.RGBA, img image.Image, src image.Rectangle, dw, dh, sw, sh int, sums, counts []uint32, xs []int) {
	y0 := 0
	for dy := range dh {
		y1 := (dy + 1) * sh / dh
		clear(sums)
		clear(counts)
		for y := y0; y < y1; y++ {
			sy := src.Min.Y + y
			for x := range sw {
				cr, cg, cb, ca := img.At(src.Min.X+x, sy).RGBA()
				i := xs[x]
				o := i * 4
				sums[o] += cr >> 8
				sums[o+1] += cg >> 8
				sums[o+2] += cb >> 8
				sums[o+3] += ca >> 8
				counts[i]++
			}
		}
		y0 = y1
		writeShrinkRow(dst, dy, dw, sums, counts)
	}
}
