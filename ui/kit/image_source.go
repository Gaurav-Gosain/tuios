package kit

import (
	"encoding/binary"
	"hash/maphash"
	"image"
	"image/color"
	"image/draw"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

var imageSeed = maphash.MakeSeed()

func contentKey(data []byte) string {
	b := make([]byte, 0, 40)
	b = append(b, "kit.image.x"...)
	b = strconv.AppendUint(b, maphash.Bytes(imageSeed, data), 36)
	b = append(b, '-')
	b = strconv.AppendInt(b, int64(len(data)), 36)
	return string(b)
}

type source struct {
	once sync.Once
	load func() (*clip, error)
	clip *clip
	fail atomic.Pointer[error]
}

func (s *source) get() *clip {
	s.once.Do(func() {
		c, err := s.load()
		if err != nil {
			s.fail.Store(&err)
			return
		}
		s.clip = c
	})
	return s.clip
}

func (s *source) err() error {
	if e := s.fail.Load(); e != nil {
		return *e
	}
	return nil
}

type lazyFrame struct {
	src  *source
	n    int
	w, h int
	part image.Rectangle
}

func (l *lazyFrame) ColorModel() color.Model { return color.RGBAModel }

func (l *lazyFrame) Bounds() image.Rectangle { return image.Rect(0, 0, l.part.Dx(), l.part.Dy()) }

func (l *lazyFrame) At(x, y int) color.Color {
	if img := l.pixels(); img != nil {
		return img.At(img.Bounds().Min.X+l.part.Min.X+x, img.Bounds().Min.Y+l.part.Min.Y+y)
	}
	return color.RGBA{}
}

func (l *lazyFrame) SubImage(r image.Rectangle) image.Image {
	c := *l
	c.part = r.Add(l.part.Min).Intersect(l.part)
	return &c
}

func (l *lazyFrame) pixels() image.Image {
	c := l.src.get()
	if c == nil || l.n >= len(c.frames) {
		return nil
	}
	img := c.frames[l.n]
	b := img.Bounds()
	if b.Dx() == l.w && b.Dy() == l.h {
		return img
	}
	full := image.NewRGBA(image.Rect(0, 0, l.w, l.h))
	draw.Draw(full, b, img, b.Min, draw.Src)
	return full
}

func (l *lazyFrame) RGBA() *image.RGBA {
	img := l.pixels()
	if img == nil {
		return nil
	}
	b := img.Bounds()
	if m, ok := img.(*image.RGBA); ok && b.Min == (image.Point{}) && l.part == b {
		return m
	}
	out := image.NewRGBA(l.Bounds())
	draw.Draw(out, out.Rect, img, b.Min.Add(l.part.Min), draw.Src)
	return out
}

func loaded(img image.Image) image.Image {
	if l, ok := img.(*lazyFrame); ok {
		if l.part != image.Rect(0, 0, l.w, l.h) {
			if m := l.RGBA(); m != nil {
				return m
			}
			return nil
		}
		return l.pixels()
	}
	return img
}

func clipTiming(data []byte, w, h int, format string) *clip {
	c := &clip{}
	switch format {
	case "gif":
		delays, loops := gifDelays(data)
		c.loops = loops
		for i, d := range delays {
			if i > 0 && (i+1)*w*h > maxAnimPixels {
				break
			}
			c.addDelay(frameDelay(d))
		}
	case "png":
		frames, _, _, _ := apngFrames(data)
		for i, fr := range frames {
			if !fr.fits(w, h) {
				continue
			}
			if i > 0 && (i+1)*w*h > maxAnimPixels {
				break
			}
			c.addDelay(fr.delay)
		}
	}
	return c
}

func (c *clip) addDelay(d time.Duration) {
	c.delays = append(c.delays, d)
	c.total += d
}

func gifDelays(data []byte) (delays []time.Duration, loops int) {
	loops = -1
	table := func(flags byte) int {
		if flags&0x80 == 0 {
			return 0
		}
		return 3 << (flags&7 + 1)
	}
	if len(data) < 13 {
		return nil, loops
	}
	p := 13 + table(data[10])
	blocks := func() (first []byte, ok bool) {
		for p < len(data) {
			n := int(data[p])
			if p+1+n > len(data) {
				return first, false
			}
			if n == 0 {
				p++
				return first, true
			}
			if first == nil {
				first = data[p+1 : p+1+n]
			}
			p += 1 + n
		}
		return first, false
	}
	delay := time.Duration(0)
	for p+1 < len(data) {
		switch data[p] {
		case 0x21:
			label := data[p+1]
			p += 2
			name := ""
			if label == 0xff && p < len(data) && p+1+int(data[p]) <= len(data) {
				name = string(data[p+1 : p+1+int(data[p])])
				p += 1 + int(data[p])
			}
			b, ok := blocks()
			switch {
			case !ok:
				return delays, loops
			case label == 0xf9 && len(b) >= 4:
				delay = time.Duration(binary.LittleEndian.Uint16(b[1:])) * 10 * time.Millisecond
			case name == "NETSCAPE2.0" && len(b) == 3 && b[0] == 1:
				loops = int(binary.LittleEndian.Uint16(b[1:]))
			}
		case 0x2c:
			if p+10 > len(data) {
				return delays, loops
			}
			p += 10 + table(data[p+9]) + 1
			if _, ok := blocks(); !ok {
				return delays, loops
			}
			delays = append(delays, delay)
			delay = 0
		default:
			return delays, loops
		}
	}
	return delays, loops
}
