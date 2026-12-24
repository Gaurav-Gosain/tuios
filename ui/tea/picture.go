package tea

import (
	"image"
	"os"
	"strings"

	bt "charm.land/bubbletea/v2"

	"tuios.dev/cell"
	"tuios.dev/ui"
)

// ImageSupport takes what Bubble Tea found out about the terminal's
// pictures. Pass it the ImageSupportMsg, then draw again. A terminal that
// shows pixels gets pictures, and any other gets block glyphs drawn by the
// parts themselves. Ask for the message with bt.RequestImageSupport.
func (h *Host) ImageSupport(m bt.ImageSupportMsg) {
	f := h.Frame
	f.Graphics = ui.GraphicsCells
	if m.Protocol != bt.ImageProtocolHalfBlocks && m.Protocol != bt.ImageProtocolAuto {
		f.Graphics = ui.GraphicsPixels
	}
	if f.CellW != m.CellWidth || f.CellH != m.CellHeight {
		h.kitty.redraw()
	}
	f.CellW, f.CellH = m.CellWidth, m.CellHeight
	h.asked = true
	h.kitty.mu.Lock()
	h.kitty.on = m.Protocol == bt.ImageProtocolKitty && !insideTmux()
	h.kitty.mu.Unlock()
	f.Buf.TouchAll()
}

var fits = [...]bt.Fit{ui.FitContain: bt.FitContain, ui.FitCover: bt.FitCover, ui.FitStretch: bt.FitStretch}

func insideTmux() bool {
	term := os.Getenv("TERM")
	return os.Getenv("TMUX") != "" || strings.HasPrefix(term, "tmux") || strings.HasPrefix(term, "screen")
}

type placedPicture struct {
	pic  ui.Picture
	part cell.Rect
}

type readyPicture struct {
	img  image.Image
	used uint64
}

type loadedPicture struct {
	h   *Host
	key string
	img image.Image
}

func (l loadedPicture) String() string {
	l.h.ready[l.key] = &readyPicture{img: l.img, used: l.h.pictured}
	l.h.images = l.h.teaImages(l.h.images[:0])
	return ""
}

func (h *Host) pictures() bt.Cmd {
	f := h.Frame
	boxes := f.Boxes()
	h.placed = h.placed[:0]
	h.pictured++
	var parts, next []cell.Rect
	var direct []kittyPlace
	var pics map[string]kittyPic
	for _, p := range f.Pictures() {
		parts = append(parts[:0], p.Clip)
		for _, b := range boxes {
			if b.Layer <= p.Layer || b.Rect.Intersect(p.Clip).Empty() {
				continue
			}
			next = next[:0]
			for _, r := range parts {
				next = subtract(next, r, b.Rect)
			}
			parts, next = next, parts
		}
		src, ok := h.sourceOf(p)
		for _, r := range parts {
			if !h.kitty.on || !ok {
				h.placed = append(h.placed, placedPicture{p, r})
				continue
			}
			if pics == nil {
				pics = map[string]kittyPic{}
			}
			of := p.Image.Bounds().Size()
			at := kittyPlace{at: r}
			at.copies[0] = kittyCopy{p.Key, sourcePart(src, p.Rect, r), of}
			for i, c := range p.Else[:min(len(p.Else), len(at.copies)-1)] {
				at.copies[i+1] = kittyCopy{c.Key, sourcePart(c.Src, p.Rect, r), c.Image.Bounds().Size()}
			}
			direct = append(direct, at)
			cw, ch := f.CellSize()
			scale := max(float64(p.Rect.W*cw)/float64(src.Dx()), float64(p.Rect.H*ch)/float64(src.Dy()))
			pics[p.Key] = kittyPic{img: p.Image, of: of, scale: max(pics[p.Key].scale, scale), others: len(p.Else) > 0 && p.Else[0].Image != p.Image}
		}
	}
	h.images = h.teaImages(h.images[:0])
	return batch(h.loads(), h.kitty.draw(direct, pics))
}

func batch(a, b bt.Cmd) bt.Cmd {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	return bt.Batch(a, b)
}

func (h *Host) sourceOf(p ui.Picture) (image.Rectangle, bool) {
	if !p.Src.Empty() {
		return p.Src, true
	}
	return image.Rectangle{Max: p.Image.Bounds().Size()}, p.Fit == ui.FitStretch && p.Key != ""
}

func (h *Host) readyImage(key string, img image.Image) image.Image {
	if _, lazy := img.(pixels); !lazy {
		return img
	}
	if r := h.ready[key]; r != nil {
		r.used = h.pictured
		return r.img
	}
	return nil
}

func (h *Host) teaImages(dst []bt.Image) []bt.Image {
	for i := range h.placed {
		p, r := &h.placed[i].pic, h.placed[i].part
		key, src := p.Key, p.Src
		img := h.readyImage(key, p.Image)
		for _, c := range p.Else {
			if img != nil {
				break
			}
			key, src, img = c.Key, c.Src, h.readyImage(c.Key, c.Image)
		}
		if img == nil {
			continue
		}
		c := image.Rect(r.X, r.Y, r.X+r.W, r.Y+r.H)
		im := bt.Image{Image: img, Key: key, X: p.Rect.X, Y: p.Rect.Y, Width: p.Rect.W, Height: p.Rect.H, Fit: fits[p.Fit], Clip: &c}
		if !src.Empty() {
			if p.Rect.W > 2*h.Frame.Buf.W || p.Rect.H > 2*h.Frame.Buf.H {
				im = sourceImage(img, key, sourcePart(src, p.Rect, r), r)
			} else {
				im = sourceImage(img, key, src, p.Rect)
				im.Clip = &c
			}
		}
		dst = append(dst, im)
	}
	return dst
}

func (h *Host) loads() bt.Cmd {
	if len(h.placed) == 0 || !h.asked {
		return nil
	}
	var cmds []bt.Cmd
	for _, p := range h.placed {
		img, lazy := p.pic.Image.(pixels)
		key := p.pic.Key
		if _, known := h.ready[key]; known || !lazy {
			continue
		}
		if h.ready == nil {
			h.ready = map[string]*readyPicture{}
		}
		h.ready[key] = &readyPicture{used: h.pictured}
		cmds = append(cmds, func() bt.Msg {
			if m := img.RGBA(); m != nil {
				return bt.RawMsg{Msg: loadedPicture{h, key, m}}
			}
			return nil
		})
	}
	for held := 0; ; {
		held = 0
		old := ""
		for key, r := range h.ready {
			if r.img == nil {
				continue
			}
			held += r.img.Bounds().Dx() * r.img.Bounds().Dy()
			if r.used < h.pictured && (old == "" || r.used < h.ready[old].used) {
				old = key
			}
		}
		if held <= kittyHeldPixels || old == "" {
			break
		}
		delete(h.ready, old)
	}
	return bt.Batch(cmds...)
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

func sourceImage(img image.Image, key string, src image.Rectangle, at cell.Rect) bt.Image {
	src = src.Add(img.Bounds().Min)
	if src != img.Bounds() {
		key += "@" + src.String()
		if s, ok := img.(interface {
			SubImage(image.Rectangle) image.Image
		}); ok {
			img = s.SubImage(src)
		}
	}
	return bt.Image{Image: img, Key: key, X: at.X, Y: at.Y, Width: at.W, Height: at.H, Fit: bt.FitStretch}
}

func subtract(dst []cell.Rect, r, cut cell.Rect) []cell.Rect {
	in := r.Intersect(cut)
	if in.Empty() {
		return append(dst, r)
	}
	if in.Y > r.Y {
		dst = append(dst, cell.Rect{X: r.X, Y: r.Y, W: r.W, H: in.Y - r.Y})
	}
	if end := in.Y + in.H; end < r.Y+r.H {
		dst = append(dst, cell.Rect{X: r.X, Y: end, W: r.W, H: r.Y + r.H - end})
	}
	if in.X > r.X {
		dst = append(dst, cell.Rect{X: r.X, Y: in.Y, W: in.X - r.X, H: in.H})
	}
	if end := in.X + in.W; end < r.X+r.W {
		dst = append(dst, cell.Rect{X: end, Y: in.Y, W: r.X + r.W - end, H: in.H})
	}
	return dst
}
