package loom

import (
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	uimotion "tuios.dev/ui/motion"
	"tuios.dev/ui/token"
)

func (c *canvas) kit(r Rect, g token.Ground, st token.State) (*ui.Frame, ui.Ctx, bool) {
	t := c.pal.Theme()
	if t == nil {
		return nil, ui.Ctx{}, false
	}
	if c.kf == nil {
		c.kf = new(*ui.Frame)
	}
	f := *c.kf
	if f == nil {
		f = &ui.Frame{}
		*c.kf = f
	}
	glyph := &ui.NerdGlyphs
	if c.pal.Depth == ASCII {
		glyph = &ui.ASCIIGlyphs
	}
	if f.Buf != c.buf || f.Theme != t || f.Glyph != glyph {
		f.Buf, f.Theme, f.Glyph = c.buf, t, glyph
		f.Begin(time.Time{})
	}
	r = r.Intersect(c.clip).Intersect(rect(0, 0, c.buf.W, c.buf.H))
	if r.Empty() {
		return nil, ui.Ctx{}, false
	}
	f.Begin(c.now)
	f.Motion = uimotion.Off
	if c.live {
		f.Motion = uimotion.Full
	}
	prev := f.Clip(cell.Rect{X: r.Min.X, Y: r.Min.Y, W: r.Dx(), H: r.Dy()})
	f.On(g, st)
	if c.cells != nil {
		*c.cells += r.Dx() * r.Dy()
	}
	return f, prev, true
}

func (s *Surface) kitGround(b *box) (token.Ground, token.State) {
	for ; b != nil; b = b.parent {
		switch b.ground {
		case RoleCursor:
			return token.Canvas, token.Selected
		case "surface":
			return token.Surface, 0
		case "card":
			return token.Raised, 0
		case "canvas":
			return token.Sunken, 0
		}
	}
	return token.Canvas, 0
}

var (
	slotBadge    = ui.SlotOf("badge")
	slotBadgeCap = ui.SlotOf("badge.cap")
)

func toneOf(role string) ui.Tone {
	switch role {
	case "accent", "accent-bright":
		return ui.Accent
	case "success":
		return ui.Success
	case "warning", "attention":
		return ui.Warning
	case "error":
		return ui.Danger
	case "info", "busy":
		return ui.Info
	}
	return ui.Neutral
}
