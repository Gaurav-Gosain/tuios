package kitlook

import (
	"image/color"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	uv "github.com/charmbracelet/ultraviolet"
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
	blit  Blitter
	line  uv.Line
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
	ground := Color(f.Buf.Tab.StyleOf(f.StyleOn(slotGround, g, 0)).Bg)
	if cap(inl.line) < w {
		inl.line = make(uv.Line, w)
	}
	line := inl.line[:w]
	clear(line)
	inl.blit.Blit([]uv.Line{line}, 0, 0, f.Buf)
	if chromekit.IsNoColor(on) {
		on = nil
	}
	for i := range line {
		if bg := line[i].Style.Bg; bg == nil || bg == Beneath || same(bg, ground) {
			line[i].Style.Bg = on
		}
		if line[i].Content == "" && line[i].Width == 0 && i > 0 && line[i-1].Width == 2 {
			continue
		}
		if line[i].Content == "" {
			line[i].Content, line[i].Width = " ", 1
		}
	}
	return line.Render()
}
