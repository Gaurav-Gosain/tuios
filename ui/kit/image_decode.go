package kit

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/draw"
	"image/gif"
	_ "image/jpeg"
	"image/png"
	"time"

	"tuios.dev/ui/imagedecode"
)

const (
	maxImagePixels = 40 << 20
	maxAnimPixels  = 24 << 20
)

var errTooLarge = errors.New("the picture is too large")

type clip struct {
	frames []image.Image
	delays []time.Duration
	total  time.Duration
	loops  int
}

func (c *clip) animated() bool { return c != nil && len(c.delays) > 1 && c.total > 0 }

func (c *clip) timing() *clip {
	t := *c
	t.frames = nil
	return &t
}

func (c *clip) at(d time.Duration) (int, time.Duration) {
	if !c.animated() {
		return 0, 0
	}
	d %= c.total
	for i, dl := range c.delays {
		if d < dl {
			return i, dl - d
		}
		d -= dl
	}
	return 0, c.delays[0]
}

func frameDelay(d time.Duration) time.Duration {
	if d < 20*time.Millisecond {
		return 100 * time.Millisecond
	}
	return d
}

func decodeClip(data []byte) (*clip, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxImagePixels/cfg.Height {
		return nil, errTooLarge
	}
	switch format {
	case "gif":
		return decodeGIF(data, cfg)
	case "png":
		if c, ok, err := decodeAPNG(data, cfg); ok || err != nil {
			return c, err
		}
	}
	img, _, err := imagedecode.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return &clip{frames: []image.Image{img}}, nil
}

func decodeGIF(data []byte, cfg image.Config) (*clip, error) {
	g, err := gif.DecodeAll(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if len(g.Image) == 1 {
		return &clip{frames: []image.Image{g.Image[0]}}, nil
	}
	w, h := cfg.Width, cfg.Height
	if g.Config.Width > 0 && g.Config.Height > 0 {
		w, h = g.Config.Width, g.Config.Height
	}
	c := &clip{loops: g.LoopCount}
	var comp compositor
	comp.reset(w, h)
	for i, fr := range g.Image {
		if i > 0 && (i+1)*w*h > maxAnimPixels {
			break
		}
		dispose := byte(0)
		if i < len(g.Disposal) {
			dispose = g.Disposal[i]
		}
		var mode byte
		switch dispose {
		case gif.DisposalBackground:
			mode = disposeClear
		case gif.DisposalPrevious:
			mode = disposePrevious
		}
		delay := 0
		if i < len(g.Delay) {
			delay = g.Delay[i]
		}
		c.add(comp.step(fr, fr.Bounds(), true, mode), frameDelay(time.Duration(delay)*10*time.Millisecond))
	}
	return c, nil
}

func (c *clip) add(img image.Image, d time.Duration) {
	c.frames = append(c.frames, img)
	c.addDelay(d)
}

const (
	disposeNone byte = iota
	disposeClear
	disposePrevious
)

type compositor struct {
	canvas *image.RGBA
	saved  *image.RGBA
}

func (c *compositor) reset(w, h int) {
	c.canvas = image.NewRGBA(image.Rect(0, 0, w, h))
}

func (c *compositor) step(fr image.Image, at image.Rectangle, over bool, dispose byte) *image.RGBA {
	at = at.Intersect(c.canvas.Bounds())
	if dispose == disposePrevious {
		if c.saved == nil {
			c.saved = image.NewRGBA(c.canvas.Bounds())
		}
		copy(c.saved.Pix, c.canvas.Pix)
	}
	op := draw.Src
	if over {
		op = draw.Over
	}
	draw.Draw(c.canvas, at, fr, fr.Bounds().Min, op)
	out := image.NewRGBA(c.canvas.Bounds())
	copy(out.Pix, c.canvas.Pix)
	switch dispose {
	case disposeClear:
		draw.Draw(c.canvas, at, image.Transparent, image.Point{}, draw.Src)
	case disposePrevious:
		copy(c.canvas.Pix, c.saved.Pix)
	}
	return out
}

var pngMagic = []byte("\x89PNG\r\n\x1a\n")

type pngChunk struct {
	typ  string
	data []byte
}

func pngChunks(data []byte) ([]pngChunk, bool) {
	if !bytes.HasPrefix(data, pngMagic) {
		return nil, false
	}
	var out []pngChunk
	for p := data[len(pngMagic):]; len(p) >= 12; {
		n := binary.BigEndian.Uint32(p)
		if uint64(n)+12 > uint64(len(p)) {
			return nil, false
		}
		out = append(out, pngChunk{typ: string(p[4:8]), data: p[8 : 8+n]})
		p = p[12+n:]
	}
	return out, true
}

type apngFrame struct {
	w, h, x, y    int
	delay         time.Duration
	dispose, over byte
	data          [][]byte
}

func (fr *apngFrame) fits(w, h int) bool {
	return len(fr.data) > 0 && fr.w > 0 && fr.h > 0 && fr.w <= w && fr.h <= h
}

func apngFrames(data []byte) (frames []*apngFrame, ihdr []byte, shared []pngChunk, err error) {
	chunks, valid := pngChunks(data)
	if !valid {
		return nil, nil, nil, nil
	}
	animated := false
	for _, ch := range chunks {
		switch ch.typ {
		case "IHDR":
			ihdr = ch.data
		case "acTL":
			animated = true
		case "PLTE", "tRNS", "gAMA", "cHRM", "sRGB", "iCCP", "sBIT":
			shared = append(shared, ch)
		}
		if ch.typ == "IDAT" {
			break
		}
	}
	if !animated || len(ihdr) != 13 {
		return nil, nil, nil, nil
	}
	var cur *apngFrame
	for _, ch := range chunks {
		switch ch.typ {
		case "fcTL":
			if len(ch.data) < 26 {
				return nil, ihdr, nil, errors.New("a frame header of the animated PNG is cut")
			}
			d := ch.data
			num, den := binary.BigEndian.Uint16(d[20:]), binary.BigEndian.Uint16(d[22:])
			if den == 0 {
				den = 100
			}
			cur = &apngFrame{
				w: int(binary.BigEndian.Uint32(d[4:])), h: int(binary.BigEndian.Uint32(d[8:])),
				x: int(binary.BigEndian.Uint32(d[12:])), y: int(binary.BigEndian.Uint32(d[16:])),
				delay:   frameDelay(time.Duration(num) * time.Second / time.Duration(den)),
				dispose: d[24], over: d[25],
			}
			frames = append(frames, cur)
		case "IDAT":
			if cur != nil {
				cur.data = append(cur.data, ch.data)
			}
		case "fdAT":
			if cur != nil && len(ch.data) > 4 {
				cur.data = append(cur.data, ch.data[4:])
			}
		}
	}
	return frames, ihdr, shared, nil
}

func decodeAPNG(data []byte, cfg image.Config) (c *clip, ok bool, err error) {
	frames, ihdr, shared, err := apngFrames(data)
	if ihdr == nil || err != nil {
		return nil, err != nil, err
	}
	w, h := cfg.Width, cfg.Height
	c = &clip{}
	var comp compositor
	comp.reset(w, h)
	for i, fr := range frames {
		if !fr.fits(w, h) {
			continue
		}
		if i > 0 && (i+1)*w*h > maxAnimPixels {
			break
		}
		img, err := png.Decode(bytes.NewReader(framePNG(ihdr, shared, fr.w, fr.h, fr.data)))
		if err != nil {
			return nil, true, err
		}
		at := image.Rect(fr.x, fr.y, fr.x+fr.w, fr.y+fr.h)
		if i == 0 && fr.dispose == disposePrevious {
			fr.dispose = disposeClear
		}
		c.add(comp.step(img, at, fr.over == 1, fr.dispose), fr.delay)
	}
	if len(c.frames) == 0 {
		return nil, true, errors.New("the animated PNG has no frames")
	}
	return c, true, nil
}

func framePNG(ihdr []byte, shared []pngChunk, w, h int, data [][]byte) []byte {
	n := len(pngMagic) + 25 + 12
	for _, ch := range shared {
		n += len(ch.data) + 12
	}
	for _, d := range data {
		n += len(d) + 12
	}
	out := make([]byte, 0, n)
	out = append(out, pngMagic...)
	hdr := make([]byte, 13)
	copy(hdr, ihdr)
	binary.BigEndian.PutUint32(hdr[0:], uint32(w)) // #nosec G115 -- bounded by the picture's size.
	binary.BigEndian.PutUint32(hdr[4:], uint32(h)) // #nosec G115 -- bounded by the picture's size.
	out = appendChunk(out, "IHDR", hdr)
	for _, ch := range shared {
		out = appendChunk(out, ch.typ, ch.data)
	}
	for _, d := range data {
		out = appendChunk(out, "IDAT", d)
	}
	return appendChunk(out, "IEND", nil)
}

func appendChunk(out []byte, typ string, data []byte) []byte {
	out = binary.BigEndian.AppendUint32(out, uint32(len(data))) // #nosec G115 -- a chunk read from a PNG.
	start := len(out)
	out = append(out, typ...)
	out = append(out, data...)
	return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(out[start:]))
}
