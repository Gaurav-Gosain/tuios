package app

import (
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/kitlook"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/charmbracelet/x/ansi"
	kcell "tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/token"
)

var (
	kpSurface = ui.Surface
	kpFrame   = ui.SlotOf("card.frame")
	kpTitle   = ui.SlotOf("palette.title")
	kpField   = ui.SlotOf("palette.field")
	kpIcon    = ui.SlotOf("palette.field.icon")
	kpCount   = ui.SlotOf("palette.field.count")
	kpCaret   = ui.SlotOf("palette.field.caret")
	kpFooter  = ui.SlotOf("palette.footer")
	kpRow     = ui.SlotOf("overlay.row")
	kpBar     = ui.SlotOf("overlay.bar")
	kpMuted   = ui.SlotOf("palette.empty")
	kpRing    = ui.SlotOf("input.frame.focus")
)

type kitPanel struct {
	Title string
	Width int
	Field *kitField
	Body  int
	Hints []overlay.Hint
	Note  string
}

type kitField struct {
	Before, At, After string
	Count             string
}

func kitPanelChrome(title, field, hints bool) int {
	return kitPanelBodyY(title, field) + kitPanelFoot(hints)
}

func kitPanelBodyY(title, field bool) int {
	t := 0
	if title {
		t = 1
	}
	if field {
		return 6 + t
	}
	return 2 + 2*t
}

func kitPanelFoot(hints bool) int {
	if hints {
		return 3
	}
	return 2
}

func (p kitPanel) top() int {
	if p.Title != "" {
		return 4
	}
	return 3
}

func (p kitPanel) bodyY() int { return kitPanelBodyY(p.Title != "", p.Field != nil) }

func (p kitPanel) size() (w, h int) {
	return p.Width + 4, kitPanelChrome(p.Title != "", p.Field != nil, len(p.Hints) > 0) + p.Body
}

func (p kitPanel) geometry() overlay.Geometry {
	w, h := p.size()
	by := p.bodyY()
	return overlay.Geometry{Width: w, Height: h, InnerWidth: p.Width, BodyX: 2, BodyY: by,
		TitleBar: overlay.Rect{X0: 0, Y0: 0, X1: w, Y1: by}}
}

func (m *OS) drawKitPanel(id string, p kitPanel, pal chromekit.Palette, body func(f *ui.Frame, r kcell.Rect)) string {
	w, h := p.size()
	f := m.kit.begin(id, w, h, pal, !m.Settings.NerdFontsOff())
	framed := f.Flat() || pal.Framed
	r := kcell.Rect{X: 0, Y: 1, W: w, H: h - 2}
	var prev ui.Ctx
	if framed {
		prev = f.On(token.Overlay, 0)
		f.Float()
		f.Fill(kcell.Rect{W: w, H: h}, f.Style(kpSurface, 0))
		kpDrawFrame(f, kcell.Rect{W: w, H: h}, kpFrame)
		m.kit.byID[id].boxed = true
	} else {
		prev = f.On(token.Overlay, 0)
		st := f.Style(kpSurface, 0)
		f.Fill(r, st)
		kpLips(f, r, f.Buf.Tab.StyleOf(st).Bg)
	}
	if p.Title != "" {
		f.TextCut(3, r.Y+1, p.Title, f.Style(kpTitle, 0), w-6)
	}
	if p.Field != nil {
		m.kpField(f, kcell.Rect{X: 2, Y: p.top(), W: w - 4, H: 1}, p.Field)
	}
	if body != nil {
		body(f, kcell.Rect{X: 1, Y: p.bodyY(), W: w - 2, H: p.Body})
	}
	if len(p.Hints) > 0 {
		foot := kcell.Rect{X: 0, Y: h - 2, W: w, H: 1}
		if framed {
			foot.X, foot.W = 1, w-2
		}
		inner := f.On(token.Raised, 0)
		fs := f.Style(kpFooter, 0)
		f.Fill(foot, fs)
		if !framed {
			kpLipRow(f, foot.X, h-1, foot.W, f.Glyph.LipBottom, f.Buf.Tab.StyleOf(fs).Bg)
		}
		room := w - 6
		if p.Note != "" {
			nw := ui.Width(p.Note)
			f.Text(w-3-nw, foot.Y, p.Note, fs, nw)
			room -= nw + 2
		}
		kit.Hints(f, kcell.Rect{X: 3, Y: foot.Y, W: max(room, 0), H: 1}, kitHintRow(p.Hints, room, 3), 3)
		f.Restore(inner)
	}
	f.Restore(prev)
	return m.kit.end(id)
}

func (m *OS) kpField(f *ui.Frame, r kcell.Rect, fd *kitField) {
	st := f.Style(kpField, 0)
	f.Fill(r, st)
	if f.Flat() {
		kpDrawFrame(f, kcell.Rect{X: r.X - 1, Y: r.Y - 1, W: r.W + 2, H: 3}, kpRing)
	} else {
		f.Lips(r, token.Raised)
	}
	f.Set(r.X+1, r.Y, f.Glyph.Search, f.Style(kpIcon, 0))
	cw := ui.Width(fd.Count)
	if cw > 0 {
		f.Text(r.X+r.W-2-cw, r.Y, fd.Count, f.Style(kpCount, 0), cw)
	}
	x := r.X + 3
	room := r.W - 3 - cw - 4
	before := fd.Before
	for ui.Width(before) > room-1 && before != "" {
		_, n := firstRuneLen(before)
		before = before[n:]
	}
	n := f.Text(x, r.Y, before, st, room-1)
	f.Set(x+n, r.Y, f.Glyph.Caret, f.Style(kpCaret, 0))
	f.Text(x+n+1, r.Y, fd.At+fd.After, st, room-n-1)
}

func firstRuneLen(s string) (rune, int) {
	for i, r := range s {
		if i > 0 {
			return r, i
		}
	}
	return 0, len(s)
}

func kitHints(hints []overlay.Hint) []kit.Hint {
	out := make([]kit.Hint, 0, len(hints))
	for i, h := range hints {
		pr := len(hints) - i
		switch {
		case h.Key == "esc" || h.Priority >= overlay.HintEssential:
			pr += 1000
		case h.Priority <= overlay.HintOptional:
			pr -= 1000
		}
		out = append(out, kit.Hint{Key: overlay.HintKey(h.Key), Label: h.Label, Priority: pr})
	}
	return out
}

func kitRow(f *ui.Frame, r kcell.Rect, st token.State) kcell.Style {
	f.Fill(r, f.Style(kpRow, st))
	if st&token.Selected != 0 && st&token.Focused != 0 && !f.Flat() {
		f.Set(r.X, r.Y, f.Glyph.Bar, f.Style(kpBar, st))
	}
	return f.Buf.Tab.StyleOf(f.Style(kpRow, st))
}

func kitLegible(f *ui.Frame, x, y, w int) {
	tab := f.Buf.Tab
	for i := max(x, 0); i < x+w && i < f.Buf.W; i++ {
		c := f.Buf.At(i, y)
		st := tab.StyleOf(c.Style)
		if st.Fg.IsDefault() || st.Bg.IsDefault() {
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

func kitHintRow(hints []overlay.Hint, room, gap int) []kit.Hint {
	hs := kitHints(hints)
	if kitHintsWidth(hs, gap) <= room {
		return hs
	}
	for i := range hs {
		hs[i].Key = overlay.ShortKey(hs[i].Key)
	}
	return hs
}

func kitHintsWidth(hs []kit.Hint, gap int) int {
	w := 0
	for i, h := range hs {
		if i > 0 {
			w += gap
		}
		w += kit.HintWidth(h)
	}
	return w
}

func kitText(f *ui.Frame, x, y, w int, s string, base uint16) {
	if w <= 0 {
		return
	}
	if ansi.StringWidth(s) > w {
		s = ansi.Truncate(s, w, "")
	}
	f.Buf.Parse(x, y, s, base)
}

func kpDrawFrame(f *ui.Frame, r kcell.Rect, slot ui.Slot) {
	st := f.Style(slot, 0)
	gl := f.Glyph.Frame
	x0, x1, y0, y1 := r.X, r.X+r.W-1, r.Y, r.Y+r.H-1
	for x := x0 + 1; x < x1; x++ {
		f.Set(x, y0, gl[4], st)
		f.Set(x, y1, gl[4], st)
	}
	for y := y0 + 1; y < y1; y++ {
		f.Set(x0, y, gl[5], st)
		f.Set(x1, y, gl[5], st)
	}
	f.Set(x0, y0, gl[0], st)
	f.Set(x1, y0, gl[1], st)
	f.Set(x0, y1, gl[2], st)
	f.Set(x1, y1, gl[3], st)
}

func kpLips(f *ui.Frame, r kcell.Rect, fill kcell.Color) {
	kpLipRow(f, r.X, r.Y-1, r.W, f.Glyph.LipTop, fill)
	kpLipRow(f, r.X, r.Y+r.H, r.W, f.Glyph.LipBottom, fill)
}

func kpLipRow(f *ui.Frame, x0, y, w int, g rune, fill kcell.Color) {
	if y < 0 || y >= f.Buf.H {
		return
	}
	tab := f.Buf.Tab
	for x := max(x0, 0); x < x0+w && x < f.Buf.W; x++ {
		under := tab.StyleOf(f.Buf.At(x, y).Style).Bg
		f.Buf.Set(x, y, kcell.Cell{Rune: uint32(g), Width: 1, Style: tab.Style(kcell.Style{Fg: fill, Bg: under})})
	}
}
