// Package kitpanel draws the kit panel: the surface, frame, title, tabs,
// search field and footer that every tuios panel shares. The app draws it
// into a kit layer, and standalone views draw it to styled text with Render.
package kitpanel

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
	slotFrame  = ui.SlotOf("card.frame")
	slotTitle  = ui.SlotOf("palette.title")
	slotField  = ui.SlotOf("palette.field")
	slotIcon   = ui.SlotOf("palette.field.icon")
	slotCount  = ui.SlotOf("palette.field.count")
	slotCaret  = ui.SlotOf("palette.field.caret")
	slotFooter = ui.SlotOf("palette.footer")
)

// Panel is one kit panel. Width is the inner width: the panel is Width+4
// cells wide. Body is the number of body rows.
type Panel struct {
	Title string
	Width int
	Field *Field
	Body  int
	Hints []overlay.Hint
	Note  string
	Boxed bool
	Tabs  []string
	Tab   int
}

// Field is the search field under the title. Idle draws no caret.
type Field struct {
	Before, At, After string
	Count             string
	Hint              string
	Idle              bool
}

// Chrome is the number of rows a panel adds around its body.
func Chrome(title, field, tabs, hints, boxed bool) int {
	return BodyY(title, field, tabs, boxed) + foot(hints, boxed)
}

// BodyY is the row the body starts on.
func BodyY(title, field, tabs, boxed bool) int {
	t := 0
	if title && !titleInEdge(boxed) {
		t = 1
	}
	y := 2 + 2*t
	if field {
		y = 6 + t
		if title && titleInEdge(boxed) {
			y = 5
		}
		if bareField(boxed) {
			y--
		}
	}
	return y + tabRows(tabs) - edge(boxed) + protoAir()
}

func tabRows(tabs bool) int {
	if tabs {
		return 2
	}
	return 0
}

func foot(hints, boxed bool) int {
	if hints {
		if !boxed {
			return 3
		}
		return 3 + protoAir()
	}
	return 2 - edge(boxed) + protoAir()
}

func protoAir() int {
	if chromekit.CurrentLook().Pad == token.PadRoomy {
		return 1
	}
	return 0
}

func titleInEdge(boxed bool) bool {
	return boxed && chromekit.CurrentLook().Title == token.TitleEdge
}

func bareField(boxed bool) bool {
	l := chromekit.CurrentLook()
	return boxed && l.Framed() && l.Surface <= 0
}

func edge(boxed bool) int {
	if boxed {
		return 0
	}
	return 1
}

// Boxed reports whether panels draw a frame: with frame_panels on, and at 16
// colours, where a fill alone does not set a panel apart.
func Boxed(pal *chromekit.Palette) bool {
	if chromekit.CurrentLook().Framed() {
		return true
	}
	return pal.Framed || theme.Depth() == chromekit.Depth16
}

// FieldY is the row of the search field.
func (p Panel) FieldY() int {
	t := 3
	switch {
	case p.Title != "" && titleInEdge(p.Boxed):
		t = 2
	case p.Title != "":
		t = 4
	}
	return t + tabRows(len(p.Tabs) > 0) - edge(p.Boxed) + protoAir()
}

func (p Panel) tabsY() int {
	if p.Title != "" && !titleInEdge(p.Boxed) {
		return 4 - edge(p.Boxed) + protoAir()
	}
	return 2 - edge(p.Boxed) + protoAir()
}

// BodyY is the row the body starts on.
func (p Panel) BodyY() int {
	return BodyY(p.Title != "", p.Field != nil, len(p.Tabs) > 0, p.Boxed)
}

// Size is the whole panel in cells.
func (p Panel) Size() (w, h int) {
	return p.Width + 4, Chrome(p.Title != "", p.Field != nil, len(p.Tabs) > 0, len(p.Hints) > 0, p.Boxed) + p.Body
}

// Geometry is the panel's layout for hit tests, without the tab rects.
func (p Panel) Geometry() overlay.Geometry {
	w, h := p.Size()
	by := p.BodyY()
	return overlay.Geometry{Width: w, Height: h, InnerWidth: p.Width, BodyX: 2, BodyY: by,
		TitleBar: overlay.Rect{X0: 0, Y0: 0, X1: w, Y1: by}}
}

// Draw draws the panel on f, which must be Size cells, and calls body with
// the body rect. It returns the geometry with the tab rects.
func (p Panel) Draw(f *ui.Frame, pal *chromekit.Palette, body func(f *ui.Frame, r kcell.Rect)) overlay.Geometry {
	geo := p.Geometry()
	w, h := p.Size()
	e := edge(p.Boxed)
	prev := f.On(token.Overlay, 0)
	surfaceH := h
	if len(p.Hints) > 0 && !p.Boxed {
		surfaceH--
	}
	f.Fill(kcell.Rect{W: w, H: surfaceH}, f.Style(ui.Surface, 0))
	if p.Boxed && !chromekit.CurrentLook().Framed() {
		f.Float()
	}
	if p.Boxed {
		frame(f, kcell.Rect{W: w, H: h}, pal)
	}
	if p.Title != "" {
		drawTitle(f, pal, p.Title, w, e, p.Boxed)
	}
	if len(p.Tabs) > 0 {
		geo.Tabs, geo.TabPrev, geo.TabNext = tabs(f, kcell.Rect{X: 1, Y: p.tabsY(), W: w - 4, H: 1}, p.Tabs, p.Tab)
	}
	if p.Field != nil {
		DrawField(f, kcell.Rect{X: 2, Y: p.FieldY(), W: w - 4, H: 1}, p.Field, pal)
	}
	if body != nil {
		body(f, kcell.Rect{X: 2, Y: p.BodyY(), W: w - 4, H: p.Body})
	}
	if len(p.Hints) > 0 {
		foot := kcell.Rect{Y: h - 2, W: w, H: 1}
		if p.Boxed {
			foot.X, foot.W = 1, w-2
		}
		inner := f.On(token.Raised, 0)
		fs := f.Style(slotFooter, 0)
		f.Fill(foot, fs)
		if !p.Boxed {
			kit.LipBelow(f, foot, f.Buf.Tab.StyleOf(fs).Bg)
		}
		room := w - 4
		if p.Note != "" {
			nw := ui.Width(p.Note)
			f.Text(w-2-nw, foot.Y, p.Note, fs, nw)
			room -= nw + 2
		}
		look := kit.HintLookOf(f)
		geo.Hints = make([]overlay.HintHit, len(p.Hints))
		kit.HintsWithHits(f, kcell.Rect{X: 2, Y: foot.Y, W: max(room, 0), H: 1}, hintRow(p.Hints, room, 3, look), 3, look, func(i int, r kcell.Rect) {
			geo.Hints[i] = overlay.HintHit{Key: p.Hints[i].Key, Chip: look == kit.ChipKeys, Rect: overlay.Rect{X0: r.X, Y0: r.Y, X1: r.X + r.W, Y1: r.Y + r.H}}
		})
		f.Restore(inner)
	}
	drawSpine(f, pal, surfaceH)
	f.Restore(prev)
	return geo
}

// Render draws the panel to styled text, with lines as the body, one per
// row. It is for views that have no kit layer to draw into.
func Render(p Panel, pal *chromekit.Palette, nerd bool, lines []string) (string, overlay.Geometry) {
	w, h := p.Size()
	var geo overlay.Geometry
	out := kitlook.Block(pal, pal.Surface, nerd, w, h, func(f *ui.Frame) {
		geo = p.Draw(f, pal, func(f *ui.Frame, r kcell.Rect) {
			base := f.Style(ui.Surface, 0)
			for i, l := range lines {
				if i >= r.H {
					break
				}
				Text(f, r.X, r.Y+i, r.W, l, base)
			}
		})
	})
	return out, geo
}

const tabsID = hit.ID(0x6b74)

func tabs(f *ui.Frame, r kcell.Rect, labels []string, active int) (rects []overlay.Rect, prev, next overlay.Rect) {
	items := make([]kit.Tab, len(labels))
	for i, l := range labels {
		items[i] = kit.Tab{Label: overlay.Truncate(l, max(r.W-6, 1))}
	}
	t := kit.Tabs{Items: items, Active: active, ID: tabsID}
	t.Draw(f, r)
	at := func(id hit.ID) overlay.Rect {
		reg, ok := f.Hits.Find(id)
		if !ok {
			return overlay.Rect{}
		}
		return overlay.Rect{X0: reg.Rect.X, Y0: reg.Rect.Y, X1: reg.Rect.X + reg.Rect.W, Y1: reg.Rect.Y + reg.Rect.H}
	}
	rects = make([]overlay.Rect, len(labels))
	for i := range labels {
		rects[i] = at(tabsID.Sub(i))
	}
	return rects, at(tabsID.Sub(-1)), at(tabsID.Sub(-3))
}

// DrawField draws the search field fd on row r. On a flat frame the field
// is boxed in the panel's own frame lines and colour.
func DrawField(f *ui.Frame, r kcell.Rect, fd *Field, pal *chromekit.Palette) {
	if f.Flat() {
		frame(f, kcell.Rect{X: r.X, Y: r.Y - 1, W: r.W, H: 3}, pal)
		r.X, r.W = r.X+1, r.W-2
	}
	st := f.Style(slotField, 0)
	f.Fill(r, st)
	if !f.Flat() {
		f.Lips(r, token.Raised)
	}
	f.Set(r.X+1, r.Y, f.Glyph.Search, f.Style(slotIcon, 0))
	cw := ui.Width(fd.Count)
	if cw > 0 {
		f.Text(r.X+r.W-2-cw, r.Y, fd.Count, f.Style(slotCount, 0), cw)
	}
	x := r.X + 3
	room := r.W - 3 - cw - 4
	before := fd.Before
	for ui.Width(before) > room-1 && before != "" {
		_, n := utf8.DecodeRuneInString(before)
		before = before[n:]
	}
	n := f.Text(x, r.Y, before, st, room-1)
	if !fd.Idle {
		f.Set(x+n, r.Y, f.Glyph.Caret, f.Style(slotCaret, 0))
	}
	if fd.Before+fd.At+fd.After == "" && fd.Hint != "" {
		f.Text(x+n+1, r.Y, fd.Hint, f.Style(slotCount, 0), room-n-1)
		return
	}
	f.Text(x+n+1, r.Y, fd.At+fd.After, st, room-n-1)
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

func hintRow(hints []overlay.Hint, room, gap int, look kit.HintLook) []kit.Hint {
	hs := kitHints(hints)
	if hintsWidth(hs, gap, look) <= room {
		return hs
	}
	for i := range hs {
		hs[i].Key = overlay.ShortKey(hs[i].Key)
	}
	return hs
}

func hintsWidth(hs []kit.Hint, gap int, look kit.HintLook) int {
	w := 0
	for i, h := range hs {
		if i > 0 {
			w += gap
		}
		w += kit.HintWidthAs(h, look)
	}
	return w
}

// Text draws styled text s at x, y, cut to w cells, on the style base.
func Text(f *ui.Frame, x, y, w int, s string, base uint16) {
	if w <= 0 {
		return
	}
	if ansi.StringWidth(s) > w {
		s = ansi.Truncate(s, w, "")
	}
	f.Buf.Parse(x, y, s, base)
}

func frame(f *ui.Frame, r kcell.Rect, pal *chromekit.Palette) {
	st := f.Style(slotFrame, 0)
	if ink := frameInk(pal); ink != nil {
		st = styleWith(f, st, ink, nil, false)
	} else if pal.Frame != nil {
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
	frameGlyphs(f, r, st, gl)
}

func frameGlyphs(f *ui.Frame, r kcell.Rect, st uint16, gl [6]rune) {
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
