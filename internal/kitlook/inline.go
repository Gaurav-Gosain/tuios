package kitlook

import (
	"image/color"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/cellconv"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/motion"
)

// PlainASCII is the kit glyph set for the ASCII-only setting: no half-block
// lips, and a bar for the focus mark.
var PlainASCII = func() ui.Glyphs {
	g := ui.ASCIIGlyphs
	g.LipTop, g.LipBottom, g.Bar = ' ', ' ', '|'
	return g
}()

// Glyphs is the kit glyph set for the chrome settings: plain ASCII when the
// ASCII-only setting is on, Nerd Font glyphs when nerd is true, and the
// default set otherwise.
func Glyphs(nerd bool) *ui.Glyphs {
	switch {
	case chromekit.UseASCII():
		return &PlainASCII
	case nerd:
		return &ui.NerdGlyphs
	}
	return &ui.ASCIIGlyphs
}

var slotGround = ui.SlotOf("hint")

var inl struct {
	sync.Mutex
	frame *ui.Frame
	tab   *cell.Table
	buf   *cell.Buffer
	blit  Blitter
	r     cellconv.Renderer
	out   []byte
}

// Inline draws a kit part on one row w cells wide, on the chrome ground on,
// and returns the row as styled text. Cells the part leaves on the frame's
// own ground take on instead, so the part sits on any chrome colour.
func Inline(p chromekit.Palette, on color.Color, nerd bool, w int, draw func(f *ui.Frame)) string {
	if w <= 0 {
		return ""
	}
	th := Theme(p)
	inl.Lock()
	defer inl.Unlock()
	f := inl.frame
	if f == nil {
		f = ui.NewFrame(w, 1, th)
		inl.frame = f
	} else if f.Buf.W != w {
		f.Buf.Resize(w, 1)
	}
	f.Theme, f.Motion, f.Glyph = th, motion.Off, Glyphs(nerd)
	f.Begin(time.Time{})
	f.Buf.Fill(cell.Rect{W: w, H: 1}, cell.Cell{Width: 1})
	g := groundOf(p, on)
	f.On(g, 0)
	draw(f)
	ground := f.Buf.Tab.StyleOf(f.StyleOn(slotGround, g, 0)).Bg
	if inl.tab == nil || inl.tab.Full() {
		inl.tab = cell.NewTable()
		inl.buf = nil
	}
	if inl.buf == nil || inl.buf.W != w {
		inl.buf = cell.NewBuffer(w, 1, inl.tab)
	}
	inl.buf.Clear()
	inl.blit.Blit(inl.buf, 0, 0, f.Buf)
	under := cell.Default
	if !chromekit.IsNoColor(on) {
		under = CellColor(on)
	}
	src := f.Buf.Row(0)
	row := inl.buf.Row(0)
	for i := range row {
		c := &row[i]
		wide := c.Width == 0 && i > 0 && row[i-1].Width == 2
		st := inl.tab.StyleOf(c.Style)
		st.Link = 0
		if c.Flags&FlagBeneath != 0 || st.Bg == cell.Default || st.Bg == ground || same(Color(st.Bg), Color(ground)) {
			st.Bg = under
		}
		c.Style = inl.tab.Style(st)
		if wide {
			continue
		}
		switch {
		case c.Width == 0 || (c.Rune == 0 && c.Flags == 0):
			c.Rune, c.Flags, c.Width = ' ', 0, 1
		case src[i].Flags&^cell.FlagCluster != 0:
			c.Rune, c.Flags = ' ', 0
		default:
			c.Flags &^= FlagBeneath
		}
	}
	inl.out = inl.r.AppendLine(inl.out[:0], inl.tab, row)
	return string(inl.out)
}
