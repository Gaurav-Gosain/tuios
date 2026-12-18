package loom

import (
	"strings"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/kit"
)

var slotMarkdown = ui.SlotOf("markdown")

// markdownWidget draws a markdown node through kit.Markdown. A tml fence in
// it draws live, unless the surface is itself inside Markdown.
type markdownWidget struct {
	md   kit.Markdown
	meas ui.Frame
}

func (s *Surface) buildMarkdown(b *box) widget {
	var raw strings.Builder
	for _, c := range b.src.Children {
		if c.IsText() {
			raw.WriteString(c.Text)
		}
	}
	w := &markdownWidget{}
	w.md.Source = strings.Trim(strings.ReplaceAll(raw.String(), "\t", "    "), "\n")
	if !s.embedded {
		w.md.Embed = MarkdownEmbed(s.opts.Limits)
	}
	return w
}

func (w *markdownWidget) frame(s *Surface) *ui.Frame {
	w.meas.Theme = s.pal.Theme()
	w.meas.Glyph = &ui.NerdGlyphs
	if s.pal.Depth == ASCII {
		w.meas.Glyph = &ui.ASCIIGlyphs
	}
	return &w.meas
}

func (w *markdownWidget) measure(s *Surface, _ *box, maxW int) (int, int) {
	f := w.frame(s)
	if f.Theme == nil {
		return maxW, strings.Count(w.md.Source, "\n") + 1
	}
	return maxW, w.md.Height(f, max(1, maxW-2))
}

func (w *markdownWidget) paint(s *Surface, b *box, c *canvas, r Rect) {
	g, st := s.kitGround(b)
	f, prev, ok := c.kit(r, g, st)
	if !ok {
		for i, l := range strings.Split(w.md.Source, "\n") {
			if r.Min.Y+i >= r.Max.Y {
				break
			}
			c.drawLine(r.Min.X, r.Min.Y+i, r.Dx(), plainLine(l, style{fg: "fg"}), alignLeft)
		}
		return
	}
	f.FillSlot(cell.Rect{X: r.Min.X, Y: r.Min.Y, W: 1, H: r.Dy()}, slotMarkdown, 0)
	w.md.Draw(f, cell.Rect{X: r.Min.X + 1, Y: r.Min.Y, W: r.Dx() - 1, H: r.Dy()})
	f.Restore(prev)
}
