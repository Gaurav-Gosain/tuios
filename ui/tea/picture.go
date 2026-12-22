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

func (h *Host) pictures() bt.Cmd {
	f, dst := h.Frame, h.images[:0]
	boxes := f.Boxes()
	var parts, next []cell.Rect
	var direct []kittyPlace
	var pics map[string]image.Image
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
		if !p.Src.Empty() {
			for _, r := range parts {
				if !h.kitty.on {
					dst = append(dst, sourceImage(p, sourcePart(p.Src, p.Rect, r), r))
					continue
				}
				if pics == nil {
					pics = map[string]image.Image{}
				}
				pics[p.Key] = p.Image
				at := kittyPlace{at: r}
				at.copies[0] = kittyCopy{p.Key, sourcePart(p.Src, p.Rect, r)}
				for i, c := range p.Else[:min(len(p.Else), len(at.copies)-1)] {
					at.copies[i+1] = kittyCopy{c.Key, sourcePart(c.Src, p.Rect, r)}
				}
				direct = append(direct, at)
			}
			continue
		}
		for _, r := range parts {
			c := image.Rect(r.X, r.Y, r.X+r.W, r.Y+r.H)
			dst = append(dst, bt.Image{
				Image: p.Image, Key: p.Key,
				X: p.Rect.X, Y: p.Rect.Y, Width: p.Rect.W, Height: p.Rect.H,
				Fit: fits[p.Fit], Clip: &c,
			})
		}
	}
	h.images = dst
	return h.kitty.draw(direct, pics)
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
