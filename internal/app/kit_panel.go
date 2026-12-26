package app

import (
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/kitlook"
	"github.com/Gaurav-Gosain/tuios/internal/kitpanel"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	kcell "tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/token"
)

var (
	kpSurface = ui.Surface
	kpRow     = ui.SlotOf("overlay.row")
	kpBar     = ui.SlotOf("overlay.bar")
	kpMuted   = ui.SlotOf("palette.empty")
)

func (m *OS) drawKitPanel(id string, p kitpanel.Panel, pal *chromekit.Palette, body func(f *ui.Frame, r kcell.Rect)) (string, overlay.Geometry) {
	w, h := p.Size()
	f := m.kit.begin(id, w, h, pal, !m.Settings.NerdFontsOff())
	m.kit.byID[id].boxed = true
	geo := p.Draw(f, pal, body)
	return m.kit.end(id), geo
}

func kitRow(f *ui.Frame, r kcell.Rect, st token.State) kcell.Style {
	f.Fill(r, f.Style(kpRow, st))
	if st&token.Selected != 0 && st&token.Focused != 0 && !f.Flat() {
		switch f.Look.Select {
		case token.SelectDefault, token.SelectBar:
			f.Set(r.X, r.Y, f.Glyph.Bar, f.Style(kpBar, st))
		case token.SelectPill:
			pillCaps(f, r, f.Style(kpRow, st), f.Style(kpSurface, 0))
		}
	}
	return f.Buf.Tab.StyleOf(f.Style(kpRow, st))
}

func kitLegible(f *ui.Frame, x, y, w int) {
	tab := f.Buf.Tab
	for i := max(x, 0); i < x+w && i < f.Buf.W; i++ {
		c := f.Buf.At(i, y)
		st := tab.StyleOf(c.Style)
		if st.Fg.IsDefault() || st.Bg.IsDefault() || c.Flags == 0 && kitShapeRune(rune(c.Rune)) {
			continue
		}
		fg, bg := kitlook.Color(st.Fg), kitlook.Color(st.Bg)
		if chromekit.ContrastRatio(fg, bg) >= chromekit.MarkFloor {
			continue
		}
		st.Fg = kitlook.CellColor(chromekit.ReadableAt(fg, bg, chromekit.MarkFloor))
		c.Style = tab.Style(st)
		f.Buf.Set(i, y, c)
	}
}

func kitShapeRune(r rune) bool {
	return r >= 0xE0B0 && r <= 0xE0BF || r >= 0x2580 && r <= 0x259F
}

func pillCaps(f *ui.Frame, r kcell.Rect, row, surface uint16) {
	if f.Glyph.CapL == ' ' || r.W < 3 {
		return
	}
	rs, ss := f.Buf.Tab.StyleOf(row), f.Buf.Tab.StyleOf(surface)
	cs := rs
	cs.Fg, cs.Bg, cs.Attrs = rs.Bg, ss.Bg, 0
	st := f.Buf.Tab.Style(cs)
	f.Set(r.X, r.Y, f.Glyph.CapL, st)
	f.Set(r.X+r.W-1, r.Y, f.Glyph.CapR, st)
}
