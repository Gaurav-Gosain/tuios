package session

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"image"
	"image/draw"
	"io"
	"os"
	"strconv"
	"sync"
	"time"

	"golang.org/x/image/webp"
)

const (
	previewWebPFrames = 4096
	previewWebPIdle   = 5 * time.Second
)

type webpFrame struct {
	off, size  int64
	rect       image.Rectangle
	delay      int
	clear, src bool
}

type webpClip struct {
	key    string
	w, h   int
	frames []webpFrame
	next   int
	canvas *image.RGBA
	idle   *time.Timer
}

var previewWebPClip struct {
	sync.Mutex
	c *webpClip
}

func webpU24(b []byte) int { return int(b[0]) | int(b[1])<<8 | int(b[2])<<16 }

func webpScan(f io.ReaderAt, size int64) *webpClip {
	var h [30]byte
	if size > previewImageMax {
		return nil
	}
	if _, err := f.ReadAt(h[:], 0); err != nil || string(h[:4]) != "RIFF" || string(h[8:16]) != "WEBPVP8X" || h[20]&2 == 0 {
		return nil
	}
	c := &webpClip{w: webpU24(h[24:]) + 1, h: webpU24(h[27:]) + 1}
	if c.w > previewImageDimMax || c.h > previewImageDimMax || int64(c.w)*int64(c.h)*4*3 > previewDecodeMax {
		return nil
	}
	screen := image.Rect(0, 0, c.w, c.h)
	for off := int64(12); off+8 <= size && len(c.frames) < previewWebPFrames; {
		var ch [24]byte
		n, _ := f.ReadAt(ch[:], off)
		if n < 8 {
			break
		}
		length := int64(binary.LittleEndian.Uint32(ch[4:]))
		if off+8+length > size {
			break
		}
		if string(ch[:4]) == "ANMF" && length > 16 && n == len(ch) {
			x, y := webpU24(ch[8:])*2, webpU24(ch[11:])*2
			fr := webpFrame{off: off + 24, size: length - 16, delay: webpU24(ch[20:]), clear: ch[23]&1 != 0, src: ch[23]&2 != 0}
			fr.rect = image.Rect(x, y, x+webpU24(ch[14:])+1, y+webpU24(ch[17:])+1)
			if !fr.rect.In(screen) {
				break
			}
			if fr.delay < 20 {
				fr.delay = previewGIFDelayMs
			}
			c.frames = append(c.frames, fr)
		}
		off += 8 + length + length&1
	}
	if len(c.frames) == 0 {
		return nil
	}
	return c
}

func (fr webpFrame) decode(f io.ReaderAt) (image.Image, error) {
	body := make([]byte, fr.size)
	if _, err := f.ReadAt(body, fr.off); err != nil && err != io.EOF {
		return nil, err
	}
	head := make([]byte, 12, 30)
	copy(head, "RIFF")
	copy(head[8:], "WEBP")
	if bytes.HasPrefix(body, []byte("ALPH")) {
		w, h := fr.rect.Dx()-1, fr.rect.Dy()-1
		head = append(head, 'V', 'P', '8', 'X', 10, 0, 0, 0, 0x10, 0, 0, 0,
			byte(w), byte(w>>8), byte(w>>16), byte(h), byte(h>>8), byte(h>>16))
	}
	binary.LittleEndian.PutUint32(head[4:], uint32(len(head)-8+len(body))) //nolint:gosec // The scan caps the file at previewImageMax.
	r := io.MultiReader(bytes.NewReader(head), bytes.NewReader(body))
	cfg, err := webp.DecodeConfig(io.MultiReader(bytes.NewReader(head), bytes.NewReader(body)))
	if err != nil {
		return nil, err
	}
	if cfg.Width != fr.rect.Dx() || cfg.Height != fr.rect.Dy() {
		return nil, noteUnreadable
	}
	img, err := webp.Decode(r)
	if err != nil {
		return nil, err
	}
	return webpColors(img), nil
}

func webpColors(img image.Image) image.Image {
	var y *image.YCbCr
	var alpha []uint8
	var stride int
	switch m := img.(type) {
	case *image.YCbCr:
		y = m
	case *image.NYCbCrA:
		y, alpha, stride = &m.YCbCr, m.A, m.AStride
	default:
		return img
	}
	b := y.Rect
	out := image.NewNRGBA(b)
	for row := range b.Dy() {
		line := out.Pix[row*out.Stride:]
		for col := range b.Dx() {
			yi, ci := y.YOffset(b.Min.X+col, b.Min.Y+row), y.COffset(b.Min.X+col, b.Min.Y+row)
			l := 76309*(int32(y.Y[yi])-16) + 1<<15
			u, v := int32(y.Cb[ci])-128, int32(y.Cr[ci])-128
			px := line[col*4 : col*4+4 : col*4+4]
			px[0] = uint8(min(max((l+104597*v)>>16, 0), 255))        //nolint:gosec // Held to 0 to 255.
			px[1] = uint8(min(max((l-25675*u-53279*v)>>16, 0), 255)) //nolint:gosec // Held to 0 to 255.
			px[2] = uint8(min(max((l+132201*u)>>16, 0), 255))        //nolint:gosec // Held to 0 to 255.
			px[3] = 0xff
			if alpha != nil {
				px[3] = alpha[row*stride+col]
			}
		}
	}
	return out
}

func (c *webpClip) whole(i int) bool {
	full := image.Rect(0, 0, c.w, c.h)
	return i == 0 || c.frames[i].src && c.frames[i].rect == full || c.frames[i-1].clear && c.frames[i-1].rect == full
}

func (c *webpClip) walk(ctx context.Context, f io.ReaderAt, from, last int, fn func(i int, canvas *image.RGBA) bool) error {
	last = min(last, len(c.frames)-1)
	start := from
	for start > 0 && !c.whole(start) && (c.canvas == nil || start != c.next) {
		start--
	}
	if c.canvas == nil || start != c.next {
		c.canvas = image.NewRGBA(image.Rect(0, 0, c.w, c.h))
	}
	for i := start; i <= last; i++ {
		if ctx.Err() != nil {
			c.canvas = nil
			return noteTooSlow
		}
		fr := c.frames[i]
		img, err := fr.decode(f)
		if err != nil {
			c.canvas = nil
			return noteUnreadable
		}
		op := draw.Over
		if fr.src {
			op = draw.Src
		}
		draw.Draw(c.canvas, fr.rect, img, img.Bounds().Min, op)
		c.next = i + 1
		more := i < from || fn(i, c.canvas)
		if fr.clear {
			draw.Draw(c.canvas, fr.rect, image.Transparent, image.Point{}, draw.Src)
		}
		if !more {
			return nil
		}
	}
	return nil
}

func previewWebPWith(ctx context.Context, f *os.File, size int64, fn func(c *webpClip) error) (moves bool, err error) {
	select {
	case previewDecodeSlot <- struct{}{}:
		defer func() { <-previewDecodeSlot }()
	case <-ctx.Done():
		return true, noteTooSlow
	}
	previewWebPClip.Lock()
	defer previewWebPClip.Unlock()
	key := f.Name() + "|" + strconv.FormatInt(size, 10)
	if fi, serr := f.Stat(); serr == nil {
		key += "|" + strconv.FormatInt(fi.ModTime().UnixNano(), 10)
	}
	c := previewWebPClip.c
	if c != nil && c.idle != nil {
		c.idle.Stop()
	}
	if c == nil || c.key != key {
		if c = webpScan(f, size); c == nil {
			previewWebPClip.c = nil
			return false, nil
		}
		c.key = key
		previewWebPClip.c = c
	}
	err = fn(c)
	c.idle = time.AfterFunc(previewWebPIdle, func() {
		previewWebPClip.Lock()
		defer previewWebPClip.Unlock()
		if previewWebPClip.c == c {
			previewWebPClip.c = nil
		}
	})
	return true, err
}

func previewWebPStill(ctx context.Context, f *os.File, size int64, maxPx, page int, out map[string]any) (moves bool, err error) {
	return previewWebPWith(ctx, f, size, func(c *webpClip) error {
		n := min(max(page, 1), len(c.frames))
		var data []byte
		var mime string
		var eerr error
		err := c.walk(ctx, f, n-1, n-1, func(_ int, canvas *image.RGBA) bool {
			scaled := fit(canvas, maxPx)
			out["image_width"], out["image_height"] = scaled.Bounds().Dx(), scaled.Bounds().Dy()
			data, mime, eerr = encodePreview(scaled, false)
			return true
		})
		if err != nil {
			return err
		}
		if eerr != nil {
			return eerr
		}
		out["kind"], out["mime"] = "image", mime
		out["width"], out["height"] = c.w, c.h
		if len(c.frames) > 1 {
			out["pages"], out["page"] = len(c.frames), n
		}
		out["image"] = base64.StdEncoding.EncodeToString(data)
		return nil
	})
}

func previewWebPPlay(ctx context.Context, f *os.File, size int64, maxPx, from, count int, out map[string]any) {
	moves, err := previewWebPWith(ctx, f, size, func(c *webpClip) error {
		out["width"], out["height"] = c.w, c.h
		out["pages"], out["frame_from"] = len(c.frames), from
		frames, delays, held := []string{}, []int{}, 0
		var err error
		if from < len(c.frames) {
			err = c.walk(ctx, f, from, from+count-1, func(i int, canvas *image.RGBA) bool {
				data, _, eerr := encodePreview(fit(canvas, maxPx), false)
				if eerr != nil {
					return false
				}
				held += len(data)
				frames = append(frames, base64.StdEncoding.EncodeToString(data))
				delays = append(delays, c.frames[i].delay)
				return held <= previewPlayBytesMax
			})
		}
		if err != nil && len(frames) == 0 {
			return err
		}
		out["frames"], out["delays"] = frames, delays
		return nil
	})
	if err != nil {
		out["note"] = err.Error()
	} else if !moves {
		out["note"] = "This picture has one frame."
	}
}
