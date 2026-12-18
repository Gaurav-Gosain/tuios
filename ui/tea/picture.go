package tea

import (
	"image"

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
	f.CellW, f.CellH = m.CellWidth, m.CellHeight
	f.Buf.TouchAll()
}

var fits = [...]bt.Fit{ui.FitContain: bt.FitContain, ui.FitCover: bt.FitCover, ui.FitStretch: bt.FitStretch}

func pictures(dst []bt.Image, f *ui.Frame) []bt.Image {
	boxes := f.Boxes()
	var parts, next []cell.Rect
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
		for _, r := range parts {
			c := image.Rect(r.X, r.Y, r.X+r.W, r.Y+r.H)
			dst = append(dst, bt.Image{
				Image: p.Image, Key: p.Key,
				X: p.Rect.X, Y: p.Rect.Y, Width: p.Rect.W, Height: p.Rect.H,
				Fit: fits[p.Fit], Clip: &c,
			})
		}
	}
	return dst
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
