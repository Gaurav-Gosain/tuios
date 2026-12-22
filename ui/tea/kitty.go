package tea

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/draw"
	"image/png"
	"math/rand/v2"
	"slices"
	"strconv"
	"sync"
	"time"

	bt "charm.land/bubbletea/v2"

	"tuios.dev/cell"
	"tuios.dev/ui"
)

const (
	kittyKept    = 4
	kittyFrames  = 8
	kittyChunk   = 4096
	kittyRedraw  = 120 * time.Millisecond
	kittyIDSpace = 0x554900
	kittySettle  = 50 * time.Millisecond
	kittyRows    = 3
)

type kittyCopy struct {
	key string
	src image.Rectangle
}

type kittyPlace struct {
	at     cell.Rect
	copies [3]kittyCopy
}

type kittyShown struct {
	kittyCopy
	part uint32
	at   cell.Rect
}

type kittyImage struct {
	id   uint32
	data []byte
	sent bool
	used uint64
}

type kittyHost struct {
	mu     sync.Mutex
	on     bool
	base   uint32
	last   uint32
	seq    uint64
	images map[string]*kittyImage
	frames [][]kittyPlace
	want   []kittyPlace
	shown  []kittyShown
	hold   time.Time
	reset  bool

	changedAt time.Time
	changed   int
	settles   uint64
	placed    time.Time
}

type kittyAgain struct {
	k *kittyHost
	n uint64
}

func (k *kittyHost) settle(rows int) bt.Cmd {
	k.mu.Lock()
	defer k.mu.Unlock()
	if rows == 0 || len(k.want) == 0 {
		return nil
	}
	now := time.Now()
	if now.Sub(k.changedAt) > kittySettle {
		k.changed = 0
	}
	k.changedAt = now
	k.changed += rows
	if k.changed < kittyRows {
		return nil
	}
	k.settles++
	again := kittyAgain{k, k.settles}
	return bt.Tick(kittySettle, func(time.Time) bt.Msg { return bt.RawMsg{Msg: again} })
}

func (a kittyAgain) String() string {
	k := a.k
	k.mu.Lock()
	defer k.mu.Unlock()
	if len(k.shown) == 0 || !k.hold.IsZero() || a.n != k.settles && time.Since(k.placed) < kittySettle {
		return ""
	}
	k.placed = time.Now()
	out := []byte("\x1b[?2026h\x1b7")
	for _, p := range k.shown {
		out = appendKittyPlace(out, k.images[p.key].id, p)
	}
	return string(append(out, "\x1b8\x1b[?2026l"...))
}

func (k *kittyHost) redraw() {
	k.mu.Lock()
	defer k.mu.Unlock()
	if !k.on || len(k.want) == 0 && len(k.shown) == 0 {
		return
	}
	k.hold, k.reset = time.Now().Add(kittyRedraw), true
}

func (k *kittyHost) draw(want []kittyPlace, pics map[string]image.Image) bt.Cmd {
	k.mu.Lock()
	defer k.mu.Unlock()
	if !k.reset && slices.Equal(want, k.want) {
		return nil
	}
	wait := time.Duration(0)
	if k.reset {
		wait = time.Until(k.hold)
	}
	k.reset = false
	k.want = want
	k.frames = append(k.frames, want)
	if len(k.frames) > kittyFrames {
		k.frames = slices.Delete(k.frames, 0, 1)
	}
	var missing []string
	for _, p := range want {
		key := p.copies[0].key
		if k.images[key] == nil {
			if k.images == nil {
				k.images = make(map[string]*kittyImage)
				k.base = uint32(1+rand.IntN(255))<<24 | kittyIDSpace
			}
			k.last = k.last%255 + 1
			k.images[key] = &kittyImage{id: k.base | k.last}
			missing = append(missing, key)
		}
	}
	return func() bt.Msg {
		for _, key := range missing {
			data := encodeKitty(pics[key])
			k.mu.Lock()
			if im := k.images[key]; im != nil {
				im.data = data
			}
			k.mu.Unlock()
		}
		if wait > 0 {
			time.Sleep(wait)
		}
		return bt.RawMsg{Msg: k}
	}
}

func (k *kittyHost) resolve(frame []kittyPlace) (shown []kittyShown, final, ok bool) {
	final = true
	for i, p := range frame {
		n := slices.IndexFunc(p.copies[:], func(c kittyCopy) bool {
			im := k.images[c.key]
			return im != nil && im.data != nil
		})
		if n < 0 {
			return nil, false, false
		}
		final = final && n == 0
		shown = append(shown, kittyShown{kittyCopy: p.copies[n], part: uint32(i + 1), at: p.at})
	}
	return shown, final, true
}

func (k *kittyHost) String() string {
	k.mu.Lock()
	defer k.mu.Unlock()
	if time.Now().Before(k.hold) {
		return ""
	}
	var want []kittyShown
	var final, ok bool
	n := len(k.frames) - 1
	for ; n >= 0; n-- {
		if want, final, ok = k.resolve(k.frames[n]); ok {
			break
		}
	}
	if n < 0 {
		return ""
	}
	if final {
		n++
	}
	k.frames = slices.Delete(k.frames, 0, n)
	if !k.hold.IsZero() {
		k.hold, k.shown = time.Time{}, nil
		for _, im := range k.images {
			im.sent = false
		}
	}
	k.seq++
	var out []byte
	for _, p := range want {
		im := k.images[p.key]
		im.used = k.seq
		if !im.sent {
			im.sent = true
			out = appendKittyImage(out, im)
		}
	}
	moved := false
	for _, p := range want {
		if slices.Contains(k.shown, p) {
			continue
		}
		if !moved {
			moved = true
			out = append(out, "\x1b7"...)
		}
		out = appendKittyPlace(out, k.images[p.key].id, p)
	}
	if moved {
		out = append(out, "\x1b8"...)
	}
	for _, p := range k.shown {
		if im := k.images[p.key]; im != nil && !slices.ContainsFunc(want, func(q kittyShown) bool { return q.key == p.key && q.part == p.part }) {
			out = append(out, "\x1b_Ga=d,d=i,q=2,i="...)
			out = strconv.AppendUint(out, uint64(im.id), 10)
			out = append(out, ",p="...)
			out = strconv.AppendUint(out, uint64(p.part), 10)
			out = append(out, "\x1b\\"...)
		}
	}
	k.shown = want
	out = k.trim(out)
	if len(out) == 0 {
		return ""
	}
	return "\x1b[?2026h" + string(out) + "\x1b[?2026l"
}

func (k *kittyHost) trim(out []byte) []byte {
	keep := kittyKept
	if len(k.shown) == 0 && len(k.frames) == 0 {
		keep = 0
	}
	for {
		held, old := 0, ""
		for key, im := range k.images {
			if im.data == nil {
				continue
			}
			held++
			if im.used < k.seq && !k.queued(key) && (old == "" || im.used < k.images[old].used) {
				old = key
			}
		}
		if held <= keep || old == "" {
			return out
		}
		if im := k.images[old]; im.sent {
			out = append(out, "\x1b_Ga=d,d=I,q=2,i="...)
			out = strconv.AppendUint(out, uint64(im.id), 10)
			out = append(out, "\x1b\\"...)
		}
		delete(k.images, old)
	}
}

func (k *kittyHost) queued(key string) bool {
	for _, f := range k.frames {
		if slices.ContainsFunc(f, func(p kittyPlace) bool { return p.copies[0].key == key }) {
			return true
		}
	}
	return false
}

func appendKittyPlace(out []byte, id uint32, p kittyShown) []byte {
	num := func(s string, n int) {
		out = append(out, s...)
		out = strconv.AppendInt(out, int64(n), 10)
	}
	num("\x1b[", p.at.Y+1)
	num(";", p.at.X+1)
	num("H\x1b_Ga=p,q=2,C=1,i=", int(id))
	num(",p=", int(p.part))
	num(",c=", p.at.W)
	num(",r=", p.at.H)
	num(",x=", p.src.Min.X)
	num(",y=", p.src.Min.Y)
	num(",w=", p.src.Dx())
	num(",h=", p.src.Dy())
	return append(out, "\x1b\\"...)
}

func appendKittyImage(out []byte, im *kittyImage) []byte {
	data := im.data
	for first := true; first || len(data) > 0; first = false {
		n := min(len(data), kittyChunk)
		out = append(out, "\x1b_G"...)
		if first {
			out = append(out, "a=t,f=100,q=2,i="...)
			out = strconv.AppendUint(out, uint64(im.id), 10)
			out = append(out, ',')
		}
		if n < len(data) {
			out = append(out, "m=1;"...)
		} else {
			out = append(out, "m=0;"...)
		}
		out = append(out, data[:n]...)
		out = append(out, "\x1b\\"...)
		data = data[n:]
	}
	return out
}

func encodeKitty(pic image.Image) []byte {
	if c, ok := pic.(interface{ RGBA() *image.RGBA }); ok {
		pic = c.RGBA()
	}
	b := pic.Bounds()
	img := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	if src, ok := pic.(*image.RGBA); ok {
		for y := range b.Dy() {
			row := img.Pix[y*img.Stride:][:b.Dx()*4]
			copy(row, src.Pix[src.PixOffset(b.Min.X, b.Min.Y+y):])
			for i := 3; i < len(row); i += 4 {
				if a := int(row[i]); a != 0 && a != 255 {
					for c := i - 3; c < i; c++ {
						row[c] = uint8(min((int(row[c])*255+a/2)/a, 255))
					}
				}
			}
		}
	} else {
		draw.Draw(img, img.Bounds(), pic, b.Min, draw.Src)
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	_ = enc.Encode(&buf, img)
	return base64.StdEncoding.AppendEncode(make([]byte, 0, base64.StdEncoding.EncodedLen(buf.Len())), buf.Bytes())
}

func sourcePart(src image.Rectangle, rect, clip cell.Rect) image.Rectangle {
	x := func(c int) int { return src.Min.X + ((c-rect.X)*src.Dx()*2+rect.W)/(2*rect.W) }
	y := func(c int) int { return src.Min.Y + ((c-rect.Y)*src.Dy()*2+rect.H)/(2*rect.H) }
	r := image.Rect(x(clip.X), y(clip.Y), x(clip.X+clip.W), y(clip.Y+clip.H))
	if r.Dx() == 0 {
		r.Max.X++
	}
	if r.Dy() == 0 {
		r.Max.Y++
	}
	return r
}

func sourceImage(p ui.Picture, src image.Rectangle, at cell.Rect) bt.Image {
	src = src.Add(p.Image.Bounds().Min)
	img := p.Image
	if s, ok := img.(interface {
		SubImage(image.Rectangle) image.Image
	}); ok {
		img = s.SubImage(src)
	}
	return bt.Image{Image: img, Key: p.Key + "@" + src.String(), X: at.X, Y: at.Y, Width: at.W, Height: at.H, Fit: bt.FitStretch}
}
