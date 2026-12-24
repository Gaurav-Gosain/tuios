package loom

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"strings"

	"tuios.dev/cell"
	"tuios.dev/ui/token"
)

const (
	pictureRows = 14
	pictureSide = 1024
	pictureKeep = 8
	pngData     = "data:image/png;base64,"
)

type pictureWidget struct{ img image.Image }

func (s *Surface) picture(src string) image.Image {
	data, ok := strings.CutPrefix(src, pngData)
	if !ok || !s.app() || s.pal.Depth > Color256 {
		return nil
	}
	if img, ok := s.pictures[src]; ok {
		return img
	}
	var img image.Image
	if raw, err := base64.StdEncoding.DecodeString(data); err == nil {
		if c, err := png.DecodeConfig(bytes.NewReader(raw)); err == nil && c.Width > 0 && c.Height > 0 && c.Width <= pictureSide && c.Height <= pictureSide {
			img, _ = png.Decode(bytes.NewReader(raw))
		}
	}
	if s.pictures == nil || len(s.pictures) >= pictureKeep {
		s.pictures = map[string]image.Image{}
	}
	s.pictures[src] = img
	return img
}

func (p *pictureWidget) fit(cols, rows int) (int, int) {
	w, h := p.img.Bounds().Dx(), p.img.Bounds().Dy()
	if cols < 1 || rows < 1 {
		return 0, 0
	}
	if tall := (cols*h + w) / (2 * w); tall <= rows {
		return cols, max(tall, 1)
	}
	return max(min(rows*2*w/h, cols), 1), rows
}

func (p *pictureWidget) measure(_ *Surface, _ *box, maxW int) (int, int) {
	_, rows := p.fit(maxW, pictureRows)
	return maxW, rows
}

func (p *pictureWidget) paint(s *Surface, _ *box, c *canvas, r Rect) {
	cols, rows := p.fit(r.Dx(), r.Dy())
	x0, y0 := r.Min.X+(r.Dx()-cols)/2, r.Min.Y+(r.Dy()-rows)/2
	for y := range rows {
		for x := range cols {
			at := image.Pt(x0+x, y0+y)
			if !at.In(c.clip) || !at.In(rect(0, 0, c.buf.W, c.buf.H)) {
				continue
			}
			top, up := p.average(x, y*2, cols, rows*2)
			low, down := p.average(x, y*2+1, cols, rows*2)
			fg, bg, g := s.pixel(top), c.bgAt(at.X, at.Y), "▀"
			switch {
			case up && down:
				bg = s.pixel(low)
			case down:
				fg, g = s.pixel(low), "▄"
			case !up:
				continue
			}
			c.buf.Set(at.X, at.Y, c.pens.cell(g, 1, c.pens.id(fg, bg, 0, "")))
			if c.cells != nil {
				*c.cells++
			}
			delete(c.links, at)
		}
	}
}

func (s *Surface) pixel(c token.RGB) cell.Color {
	if s.pal.Depth == TrueColor {
		return cell.RGB(c.R, c.G, c.B)
	}
	return cell.Index(token.To256(c))
}

func (p *pictureWidget) average(x, y, cols, rows int) (token.RGB, bool) {
	b := p.img.Bounds()
	x0, x1 := x*b.Dx()/cols, max((x+1)*b.Dx()/cols, x*b.Dx()/cols+1)
	y0, y1 := y*b.Dy()/rows, max((y+1)*b.Dy()/rows, y*b.Dy()/rows+1)
	var red, green, blue, alpha, n uint32
	for j := y0; j < y1; j++ {
		for i := x0; i < x1; i++ {
			r, g, bl, a := p.img.At(b.Min.X+i, b.Min.Y+j).RGBA()
			red, green, blue, alpha, n = red+r>>8, green+g>>8, blue+bl>>8, alpha+a>>8, n+1
		}
	}
	if alpha < n*128 {
		return token.RGB{}, false
	}
	part := func(v uint32) uint8 { return uint8(min(v*255/alpha, 255)) } // #nosec G115 -- at most 255.
	return token.RGB{R: part(red), G: part(green), B: part(blue)}, true
}
