package termview

import (
	"bytes"
	"compress/zlib"
	"image"
	"image/png"
	"io"
	"sync"

	"tuios.dev/vt"
)

const (
	pictureSide   = 8192
	picturePixels = 32 << 20
	pictureBytes  = 48 << 20
)

// Picture is one image a program sent to the pane. Its pixels are made on
// another goroutine, so a large one does not hold up the pane.
type Picture struct {
	// Cache is for the painter: its own form of the image.
	Cache any

	w, h    int
	refused string
	mu      sync.Mutex
	img     image.Image
	prev    *Picture
}

// Refused says why the daemon does not send this picture, as one of the
// Picture constants of daemonclient, or is empty.
func (p *Picture) Refused() string { return p.refused }

// Size is the image's size in pixels.
func (p *Picture) Size() (w, h int) { return p.w, p.h }

// Image is the image, or nil until its pixels are made.
func (p *Picture) Image() image.Image {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.img
}

func (p *Picture) shown() *Picture {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.img != nil || p.prev == nil {
		return p
	}
	return p.prev
}

func (p *Picture) follow(old *Picture) {
	if old == nil || old == p || p.refused != "" || old.w != p.w || old.h != p.h {
		return
	}
	old = old.shown()
	if old.Image() == nil {
		return
	}
	p.mu.Lock()
	if p.img == nil {
		p.prev = old
	}
	p.mu.Unlock()
}

func (p *Picture) set(img image.Image) {
	p.mu.Lock()
	p.img, p.prev = img, nil
	p.mu.Unlock()
}

func (p *Picture) bytes() int {
	if p.refused != "" {
		return 0
	}
	return p.w * p.h * 4
}

func pictureFits(w, h int) bool {
	return w > 0 && h > 0 && w <= pictureSide && h <= pictureSide && w*h <= picturePixels
}

func inflate(data []byte, most int) []byte {
	z, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	defer z.Close()
	out, err := io.ReadAll(io.LimitReader(z, int64(most)))
	if err != nil {
		return nil
	}
	return out
}

func kittyPicture(cmd *vt.KittyCommand, data []byte, made func()) *Picture {
	format := cmd.Format
	if format == 0 {
		format = vt.KittyFormatRGBA
	}
	packed := cmd.Compression == vt.KittyCompressionZlib
	if format == vt.KittyFormatPNG {
		if packed {
			data = inflate(data, pictureBytes)
		}
		c, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil || !pictureFits(c.Width, c.Height) {
			return nil
		}
		p := &Picture{w: c.Width, h: c.Height}
		go func() {
			if img, err := png.Decode(bytes.NewReader(data)); err == nil {
				p.set(img)
				made()
			}
		}()
		return p
	}
	w, h := cmd.Width, cmd.Height
	if !pictureFits(w, h) {
		return nil
	}
	depth := 4
	if format == vt.KittyFormatRGB {
		depth = 3
	}
	if packed {
		data = inflate(data, w*h*depth)
	}
	if len(data) < w*h*depth {
		return nil
	}
	img := &image.NRGBA{Pix: data[:w*h*depth], Stride: w * 4, Rect: image.Rect(0, 0, w, h)}
	if depth == 3 {
		pix := make([]byte, w*h*4)
		for i, j := 0, 0; j < len(pix); i, j = i+3, j+4 {
			pix[j], pix[j+1], pix[j+2], pix[j+3] = data[i], data[i+1], data[i+2], 0xff
		}
		img.Pix = pix
	}
	return &Picture{w: w, h: h, img: img}
}

func sixelPicture(cmd *vt.SixelCommand, made func()) *Picture {
	if cmd == nil || !pictureFits(cmd.Width, cmd.Height) {
		return nil
	}
	p := &Picture{w: cmd.Width, h: cmd.Height}
	go func() {
		img := vt.DecodeSixel(cmd)
		if img == nil {
			return
		}
		r := image.Rect(0, 0, img.Width, img.Height)
		p.set(&image.NRGBA{Pix: img.RGBA(r), Stride: img.Width * 4, Rect: r})
		made()
	}()
	return p
}
