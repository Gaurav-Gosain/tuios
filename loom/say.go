package loom

import (
	"strings"
	"time"

	"tuios.dev/cell"
	"tuios.dev/tml"
	"tuios.dev/ui"
	"tuios.dev/ui/token"
)

type said struct {
	text  string
	until time.Time
}

// Say shows text over the bottom of the surface for a few seconds, as the say
// action does. The host draws the surface again after NextFrame.
func (s *Surface) Say(text string) {
	text = strings.Join(strings.Fields(tml.Sanitize(text)), " ")
	stay := 2500*time.Millisecond + time.Duration(min(len(text), 120))*40*time.Millisecond
	s.said, s.repaint = said{text: text, until: s.timeNow().Add(stay)}, true
}

func (s *Surface) hear(res *Result) {
	keep := res.Effects[:0]
	for _, e := range res.Effects {
		if e.Action != "say" {
			keep = append(keep, e)
			continue
		}
		s.Say(tml.Stringify(e.Value))
		res.Redraw = true
	}
	res.Effects = keep
	if len(keep) == 0 {
		res.Effects = nil
	}
}

func (s *Surface) hush() {
	if s.said.text != "" && !s.timeNow().Before(s.said.until) {
		s.said, s.repaint = said{}, true
	}
}

func (s *Surface) paintSaid(c *canvas) {
	if s.said.text == "" || s.w < 5 || s.h < 1 {
		return
	}
	text := s.said.text
	if width(text) > s.w-6 {
		text = truncate(text, max(s.w-6, 0), "…")
	}
	w := width(text) + 6
	r := rect((s.w-w)/2, max(s.h-2, 0), min(w, s.w), 1)
	f, prev, ok := c.kit(r, token.Canvas, 0)
	if !ok {
		return
	}
	defer f.Restore(prev)
	s.addDamage(r)
	if f.Flat() {
		f.Text(r.Min.X, r.Min.Y, " "+text+" ", f.Style(ui.TextTone.Tone(ui.Info), 0), r.Dx())
		return
	}
	cp, body := f.Style(slotBadgeCap.Tone(ui.Info), 0), f.Style(slotBadge.Tone(ui.Info), 0)
	f.Fill(cell.Rect{X: r.Min.X + 1, Y: r.Min.Y, W: r.Dx() - 2, H: 1}, body)
	f.Set(r.Min.X, r.Min.Y, f.Glyph.CapL, cp)
	f.Set(r.Max.X-1, r.Min.Y, f.Glyph.CapR, cp)
	bold := f.Buf.Tab.StyleOf(body)
	bold.Attrs |= cell.Bold
	f.Text(r.Min.X+3, r.Min.Y, text, f.Buf.Tab.Style(bold), r.Dx()-6)
}
