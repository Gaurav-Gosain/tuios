package cli

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	_ "image/jpeg"
	"image/png"
	"io"
	"path/filepath"
)

const (
	pictureBytes  = 40 << 20
	picturePixels = 100 << 20
	pictureWide   = 160
	pictureTall   = 120
)

func readPicture(name string) ([]byte, error) {
	f, err := openRows(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	raw, err := io.ReadAll(io.LimitReader(f, pictureBytes+1))
	if err != nil {
		return nil, errors.New(filepath.Base(name) + " does not open. Check that you may read it")
	}
	if len(raw) > pictureBytes {
		return nil, errors.New("this picture is too big. Choose a smaller one")
	}
	return smallPicture(raw)
}

func smallPicture(raw []byte) ([]byte, error) {
	c, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || c.Width < 1 || c.Height < 1 {
		return nil, errors.New("this file is not a PNG or JPG picture")
	}
	if c.Width > picturePixels/c.Height {
		return nil, errors.New("this picture is too big. Choose a smaller one")
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, errors.New("this picture is damaged. Choose another one")
	}
	turn := turnOf(raw)
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if turn >= 5 {
		w, h = h, w
	}
	cols, rows := w, h
	if cols > pictureWide {
		cols, rows = pictureWide, max(h*pictureWide/w, 1)
	}
	if rows > pictureTall {
		cols, rows = max(w*pictureTall/h, 1), pictureTall
	}
	out := image.NewNRGBA(image.Rect(0, 0, cols, rows))
	for y := range rows {
		for x := range cols {
			out.SetNRGBA(x, y, boxOf(img, turn, x*w/cols, y*h/rows, max((x+1)*w/cols, x*w/cols+1), max((y+1)*h/rows, y*h/rows+1)))
		}
	}
	var to bytes.Buffer
	e := png.Encoder{CompressionLevel: png.BestCompression}
	if err := e.Encode(&to, out); err != nil {
		return nil, err
	}
	return to.Bytes(), nil
}

func boxOf(img image.Image, turn, x0, y0, x1, y1 int) color.NRGBA {
	b := img.Bounds()
	stepX, stepY := max((x1-x0)/8, 1), max((y1-y0)/8, 1)
	var r, g, bl, a, n uint64
	for y := y0; y < y1; y += stepY {
		for x := x0; x < x1; x += stepX {
			i, j := x, y
			switch turn {
			case 2:
				i = b.Dx() - 1 - x
			case 3:
				i, j = b.Dx()-1-x, b.Dy()-1-y
			case 4:
				j = b.Dy() - 1 - y
			case 5:
				i, j = y, x
			case 6:
				i, j = y, b.Dy()-1-x
			case 7:
				i, j = b.Dx()-1-y, b.Dy()-1-x
			case 8:
				i, j = b.Dx()-1-y, x
			}
			cr, cg, cb, ca := img.At(b.Min.X+i, b.Min.Y+j).RGBA()
			r, g, bl, a, n = r+uint64(cr), g+uint64(cg), bl+uint64(cb), a+uint64(ca), n+1
		}
	}
	if a == 0 {
		return color.NRGBA{}
	}
	part := func(v uint64) uint8 { return uint8(min(v*255/a, 255)) }              // #nosec G115 -- at most 255.
	return color.NRGBA{R: part(r), G: part(g), B: part(bl), A: uint8(a / n >> 8)} // #nosec G115 -- at most 255.
}

// A phone keeps a photo as the sensor saw it, and writes beside it how to turn it.
func turnOf(raw []byte) int {
	if len(raw) < 4 || raw[0] != 0xff || raw[1] != 0xd8 {
		return 1
	}
	for p := raw[2:]; len(p) >= 4 && p[0] == 0xff && p[1] != 0xda; {
		n := int(binary.BigEndian.Uint16(p[2:])) + 2
		if n > len(p) || n < 4 {
			return 1
		}
		if body := p[4:n]; p[1] == 0xe1 && bytes.HasPrefix(body, []byte("Exif\x00\x00")) {
			return turnIn(body[6:])
		}
		p = p[n:]
	}
	return 1
}

func turnIn(t []byte) int {
	var order binary.ByteOrder = binary.BigEndian
	if len(t) < 8 {
		return 1
	}
	if t[0] == 'I' {
		order = binary.LittleEndian
	}
	at := int64(order.Uint32(t[4:]))
	if at+2 > int64(len(t)) {
		return 1
	}
	count := int64(order.Uint16(t[at:]))
	for i := range count {
		e := at + 2 + i*12
		if e+12 > int64(len(t)) {
			return 1
		}
		if order.Uint16(t[e:]) == 0x112 {
			if v := int(order.Uint16(t[e+8:])); v >= 1 && v <= 8 {
				return v
			}
			return 1
		}
	}
	return 1
}
