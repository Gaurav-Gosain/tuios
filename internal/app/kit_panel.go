package app

import (
	"unicode/utf8"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/kitlook"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"github.com/charmbracelet/x/ansi"
	kcell "tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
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
	Boxed bool
	Tabs  []string
	Tab   int
}

type kitField struct {
	Before, At, After string
	Count             string
	Hint              string
}

func kitPanelChrome(title, field, tabs, hints, boxed bool) int {
	return kitPanelBodyY(title, field, tabs, boxed) + kitPanelFoot(hints, boxed)
}

func kitPanelBodyY(title, field, tabs, boxed bool) int {
	t := 0
	if title {
		t = 1
	}
	y := 2 + 2*t
	if field {
		y = 6 + t
	}
	return y + kitTabRows(tabs) - kitEdge(boxed)
}

func kitTabRows(tabs bool) int {
	if tabs {
		return 2
	}
	return 0
}

func kitPanelFoot(hints, boxed bool) int {
	if hints {
		return 3 - kitEdge(boxed)
	}
	return 2 - kitEdge(boxed)
}

func kitEdge(boxed bool) int {
	if boxed {
		return 0
	}
	return 1
}

func kitBoxed(pal chromekit.Palette) bool {
	return pal.Framed || theme.Depth() == chromekit.Depth16
}

func (p kitPanel) top() int {
	t := 3
	if p.Title != "" {
		t = 4
	}
	return t + kitTabRows(len(p.Tabs) > 0) - kitEdge(p.Boxed)
}

func (p kitPanel) tabsY() int {
	if p.Title != "" {
		return 4 - kitEdge(p.Boxed)
	}
	return 2 - kitEdge(p.Boxed)
}

func (p kitPanel) bodyY() int {
	return kitPanelBodyY(p.Title != "", p.Field != nil, len(p.Tabs) > 0, p.Boxed)
}

func (p kitPanel) size() (w, h int) {
	return p.Width + 4, kitPanelChrome(p.Title != "", p.Field != nil, len(p.Tabs) > 0, len(p.Hints) > 0, p.Boxed) + p.Body
}

func (p kitPanel) geometry() overlay.Geometry {
	w, h := p.size()
	by := p.bodyY()
	return overlay.Geometry{Width: w, Height: h, InnerWidth: p.Width, BodyX: 2, BodyY: by,
		TitleBar: overlay.Rect{X0: 0, Y0: 0, X1: w, Y1: by}}
}

func (m *OS) drawKitPanel(id string, p kitPanel, pal chromekit.Palette, body func(f *ui.Frame, r kcell.Rect)) (string, overlay.Geometry) {
	geo := p.geometry()
	w, h := p.size()
	f := m.kit.begin(id, w, h, pal, !m.Settings.NerdFontsOff())
	edge := kitEdge(p.Boxed)
	prev := f.On(token.Overlay, 0)
	m.kit.byID[id].boxed = true
	f.Fill(kcell.Rect{W: w, H: h}, f.Style(kpSurface, 0))
	if p.Boxed {
		f.Float()
		kpPanelFrame(f, kcell.Rect{W: w, H: h}, pal)
	}
	if p.Title != "" {
		f.TextCut(2, 2-edge, p.Title, f.Style(kpTitle, 0), w-4)
	}
	if len(p.Tabs) > 0 {
		geo.Tabs, geo.TabPrev, geo.TabNext = kpTabs(f, kcell.Rect{X: 2, Y: p.tabsY(), W: w - 4, H: 1}, p.Tabs, p.Tab)
	}
	if p.Field != nil {
		m.kpField(f, kcell.Rect{X: 2, Y: p.top(), W: w - 4, H: 1}, p.Field)
	}
	if body != nil {
		body(f, kcell.Rect{X: 2, Y: p.bodyY(), W: w - 4, H: p.Body})
	}
	if len(p.Hints) > 0 {
		foot := kcell.Rect{X: 0, Y: h - 1, W: w, H: 1}
		if p.Boxed {
			foot = kcell.Rect{X: 1, Y: h - 2, W: w - 2, H: 1}
		}
		inner := f.On(token.Raised, 0)
		fs := f.Style(kpFooter, 0)
		f.Fill(foot, fs)
		room := w - 4
		if p.Note != "" {
			nw := ui.Width(p.Note)
			f.Text(w-2-nw, foot.Y, p.Note, fs, nw)
			room -= nw + 2
		}
		kit.Hints(f, kcell.Rect{X: 2, Y: foot.Y, W: max(room, 0), H: 1}, kitHintRow(p.Hints, room, 3), 3)
		f.Restore(inner)
	}
	f.Restore(prev)
	return m.kit.end(id), geo
}

const kpTabsID = hit.ID(0x6b74)

func kpTabs(f *ui.Frame, r kcell.Rect, labels []string, active int) (tabs []overlay.Rect, prev, next overlay.Rect) {
	items := make([]kit.Tab, len(labels))
	for i, l := range labels {
		items[i] = kit.Tab{Label: overlay.Truncate(l, max(r.W-6, 1))}
	}
	t := kit.Tabs{Items: items, Active: active, ID: kpTabsID}
	t.Draw(f, r)
	at := func(id hit.ID) overlay.Rect {
		reg, ok := f.Hits.Find(id)
		if !ok {
			return overlay.Rect{}
		}
		return overlay.Rect{X0: reg.Rect.X, Y0: reg.Rect.Y, X1: reg.Rect.X + reg.Rect.W, Y1: reg.Rect.Y + reg.Rect.H}
	}
	tabs = make([]overlay.Rect, len(labels))
	for i := range labels {
		tabs[i] = at(kpTabsID.Sub(i))
	}
	return tabs, at(kpTabsID.Sub(-1)), at(kpTabsID.Sub(-3))
}

func (m *OS) kpField(f *ui.Frame, r kcell.Rect, fd *kitField) {
	if f.Flat() {
		kpDrawFrame(f, kcell.Rect{X: r.X, Y: r.Y - 1, W: r.W, H: 3}, kpRing)
		r.X, r.W = r.X+1, r.W-2
	}
	st := f.Style(kpField, 0)
	f.Fill(r, st)
	if !f.Flat() {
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
	if fd.Before+fd.At+fd.After == "" && fd.Hint != "" {
		f.Text(x+n+1, r.Y, fd.Hint, f.Style(kpCount, 0), room-n-1)
		return
	}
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

func kpPanelFrame(f *ui.Frame, r kcell.Rect, pal chromekit.Palette) {
	st := f.Style(kpFrame, 0)
	if pal.Frame != nil {
		s := f.Buf.Tab.StyleOf(st)
		s.Fg = kitlook.CellColor(pal.Frame)
		st = f.Buf.Tab.Style(s)
	}
	tl, tr, bl, br, h, v := overlay.PanelFrame(pal)
	var gl [6]rune
	for i, s := range [...]string{tl, tr, bl, br, h, v} {
		gl[i] = ' '
		if s != "" {
			gl[i], _ = utf8.DecodeRuneInString(s)
		}
	}
	kpFrameGlyphs(f, r, st, gl)
}

func kpDrawFrame(f *ui.Frame, r kcell.Rect, slot ui.Slot) {
	kpFrameGlyphs(f, r, f.Style(slot, 0), f.Glyph.Frame)
}

func kpFrameGlyphs(f *ui.Frame, r kcell.Rect, st uint16, gl [6]rune) {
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
