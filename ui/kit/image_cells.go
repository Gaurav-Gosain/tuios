package kit

import (
	"image"
	"image/color"

	xdraw "golang.org/x/image/draw"

	"tuios.dev/cell"
	"tuios.dev/shot/mosaic"
	"tuios.dev/ui"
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

type cellsKey struct {
	cols, rows int
	src        image.Rectangle
	blocks     Blocks
	depth      token.Depth
	ground     token.RGB
	tab        *cell.Table
	gen        uint32
}

type cellsCache struct {
	key    cellsKey
	frames [][]cell.Cell
}

func encodeCells(f *ui.Frame, img image.Image, src image.Rectangle, cols, rows int, blocks Blocks, ground token.RGB) []cell.Cell {
	pw, ph := cols*samplesX, rows*samplesY
	scaled := image.NewRGBA(image.Rect(0, 0, pw, ph))
	if src.Dx() >= 2*pw && src.Dy() >= 2*ph {
		boxShrink(scaled, img, src)
	} else {
		xdraw.BiLinear.Scale(scaled, scaled.Bounds(), img, src, xdraw.Src, nil)
	}
	g := color.RGBA{ground.R, ground.G, ground.B, 255}
	colors := mosaic.TrueColor
	switch f.Depth() {
	case token.Color256:
		colors = mosaic.XTerm256
	case token.Color16, token.NoColor:
		colors = mosaic.ANSI16
	}
	mc := mosaic.Encode(indexRGBA(scaled, g), samplesX, samplesY, rows, cols, blocks.kind(), colors)
	out := make([]cell.Cell, len(mc))
	tab := f.Buf.Tab
	groundID := f.Style(slotImage, 0)
	gst := tab.StyleOf(groundID)
	ids := make(map[cell.Style]uint16)
	for i, c := range mc {
		if c.Clear {
			out[i] = cell.BlankStyle(groundID)
			continue
		}
		st := cell.Style{Fg: cellColor(c.Fg, c.FgIndex, colors), Bg: cellColor(c.Bg, c.BgIndex, colors)}
		if c.Bg.A == 0 {
			st.Bg = gst.Bg
		}
		if c.Fg.A == 0 {
			st.Fg = gst.Bg
		}
		id, ok := ids[st]
		if !ok {
			id = tab.Style(st)
			ids[st] = id
		}
		out[i] = glyphCell(tab, c.Glyph, id)
	}
	return out
}

func glyphCell(tab *cell.Table, g string, st uint16) cell.Cell {
	if g == "" {
		return cell.BlankStyle(st)
	}
	return tab.TextCell(g, 1, st)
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

func indexRGBA(img *image.RGBA, ground color.RGBA) mosaic.Indexed {
	b := img.Bounds()
	out := mosaic.Indexed{Width: b.Dx(), Height: b.Dy(), Pix: make([]uint16, b.Dx()*b.Dy())}
	for mask := uint8(0xff); ; mask <<= 1 {
		seen := make(map[color.RGBA]uint16)
		out.Palette = out.Palette[:0]
		full := false
		for i := range out.Pix {
			p := img.Pix[i*4 : i*4+4 : i*4+4]
			if p[3] < 128 {
				out.Pix[i] = 0
				continue
			}
			c := color.RGBA{overChannel(p[0], ground.R, p[3]) & mask, overChannel(p[1], ground.G, p[3]) & mask, overChannel(p[2], ground.B, p[3]) & mask, 255}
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
			out.Pix[i] = n
		}
		if !full {
			return out
		}
	}
}

func overChannel(v, g, a uint8) uint8 {
	return uint8(uint16(v) + uint16(g)*uint16(255-a)/255) // #nosec G115 -- premultiplied, so at most 255.
}

func boxShrink(dst *image.RGBA, img image.Image, src image.Rectangle) {
	src = src.Add(img.Bounds().Min)
	dw, dh := dst.Rect.Dx(), dst.Rect.Dy()
	sw, sh := src.Dx(), src.Dy()
	sums := make([]uint32, dw*4)
	counts := make([]uint32, dw)
	xs := make([]int, sw)
	for x := range sw {
		xs[x] = x * dw / sw
	}
	ycc, _ := img.(*image.YCbCr)
	rgba, _ := img.(*image.RGBA)
	nrgba, _ := img.(*image.NRGBA)
	y0 := 0
	for dy := range dh {
		y1 := (dy + 1) * sh / dh
		clear(sums)
		clear(counts)
		for y := y0; y < y1; y++ {
			sy := src.Min.Y + y
			for x := range sw {
				sx := src.Min.X + x
				var r, g, b, a uint32
				switch {
				case ycc != nil:
					yi, ci := ycc.YOffset(sx, sy), ycc.COffset(sx, sy)
					rr, gg, bb := color.YCbCrToRGB(ycc.Y[yi], ycc.Cb[ci], ycc.Cr[ci])
					r, g, b, a = uint32(rr), uint32(gg), uint32(bb), 255
				case rgba != nil:
					p := rgba.Pix[rgba.PixOffset(sx, sy):]
					r, g, b, a = uint32(p[0]), uint32(p[1]), uint32(p[2]), uint32(p[3])
				case nrgba != nil:
					p := nrgba.Pix[nrgba.PixOffset(sx, sy):]
					a = uint32(p[3])
					r, g, b = uint32(p[0])*a/255, uint32(p[1])*a/255, uint32(p[2])*a/255
				default:
					cr, cg, cb, ca := img.At(sx, sy).RGBA()
					r, g, b, a = cr>>8, cg>>8, cb>>8, ca>>8
				}
				i := xs[x]
				sums[i*4] += r
				sums[i*4+1] += g
				sums[i*4+2] += b
				sums[i*4+3] += a
				counts[i]++
			}
		}
		y0 = y1
		row := dst.Pix[dy*dst.Stride:]
		for x := range dw {
			n := max(counts[x], 1)
			for k := range 4 {
				row[x*4+k] = uint8(sums[x*4+k] / n) // #nosec G115 -- a mean of bytes.
			}
		}
	}
}
