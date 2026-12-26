package kitpanel

import (
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/kitlook"
	kcell "tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/token"
)

func styleWith(f *ui.Frame, base uint16, fg, bg any, bold bool) uint16 {
	s := f.Buf.Tab.StyleOf(base)
	if c, ok := fg.(interface{ RGBA() (r, g, b, a uint32) }); ok && c != nil {
		s.Fg = kitlook.CellColor(c)
	}
	if c, ok := bg.(interface{ RGBA() (r, g, b, a uint32) }); ok && c != nil {
		s.Bg = kitlook.CellColor(c)
	}
	if bold {
		s.Attrs |= kcell.Bold
	} else {
		s.Attrs &^= kcell.Bold
	}
	return f.Buf.Tab.Style(s)
}

func drawTitle(f *ui.Frame, pal *chromekit.Palette, title string, w, e int, boxed bool) {
	base := f.Style(slotTitle, 0)
	switch chromekit.CurrentLook().Title {
	case token.TitleTab:
		tw := min(ui.Width(title), w-8)
		st := styleWith(f, base, pal.FgDim, pal.Card, false)
		y := 2 - e + protoAir()
		f.Fill(kcell.Rect{X: 2, Y: y, W: tw + 2, H: 1}, st)
		f.TextCut(3, y, title, st, tw)
	case token.TitleEdge:
		if !boxed {
			f.TextCut(3, 2-e+protoAir(), title, styleWith(f, base, pal.FgDim, pal.Surface, false), w-6)
			return
		}
		st := styleWith(f, base, pal.FgDim, pal.Surface, false)
		tw := min(ui.Width(title), w-8)
		f.Set(2, 0, ' ', st)
		f.TextCut(3, 0, title, st, tw)
		f.Set(3+tw, 0, ' ', st)
	case token.TitleAccent:
		f.TextCut(3, 2-e+protoAir(), title, styleWith(f, base, pal.Accent, pal.Surface, false), w-6)
	case token.TitlePlain:
		f.TextCut(3, 2-e+protoAir(), title, styleWith(f, base, pal.FgDim, pal.Surface, false), w-6)
	default:
		f.TextCut(3, 2-e, title, base, w-6)
	}
}

func frameInk(pal *chromekit.Palette) any {
	if chromekit.CurrentLook().Framed() {
		return chromekit.MixColors(pal.Surface, pal.Fg, 0.20)
	}
	return nil
}

func drawSpine(f *ui.Frame, pal *chromekit.Palette, h int) {
	if chromekit.CurrentLook().Edge != token.EdgeSpine || f.Flat() {
		return
	}
	st := styleWith(f, f.Style(ui.Surface, 0), pal.Accent, pal.Surface, false)
	for y := range h {
		f.Set(0, y, '▎', st)
	}
}
