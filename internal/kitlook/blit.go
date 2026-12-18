package kitlook

import (
	"image/color"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"tuios.dev/cell"
)

// Blitter copies kit cells into compositor lines. It keeps the converted
// style of each style id and the text of each wide rune, so a warm copy does
// not allocate.
type Blitter struct {
	tab    *cell.Table
	gen    uint32
	styles []uv.Style
	known  []bool
	runes  map[uint32]string
}

func (b *Blitter) style(t *cell.Table, id uint16) uv.Style {
	if t != b.tab || t.Gen() != b.gen {
		b.tab, b.gen = t, t.Gen()
		clear(b.known)
	}
	if int(id) >= len(b.known) {
		n := int(id) + 64
		b.styles = append(b.styles, make([]uv.Style, n-len(b.styles))...)
		b.known = append(b.known, make([]bool, n-len(b.known))...)
	}
	if !b.known[id] {
		s := t.StyleOf(id)
		b.styles[id] = uv.Style{Fg: Color(s.Fg), Bg: Color(s.Bg), UnderlineColor: Color(s.Ul),
			Underline: uv.Underline(s.Underline), Attrs: uint8(s.Attrs)}
		b.known[id] = true
	}
	return b.styles[id]
}

func (b *Blitter) text(t *cell.Table, c cell.Cell) string {
	switch {
	case c.Flags&cell.FlagCluster != 0:
		return t.ClusterOf(c.Rune)
	case c.Flags != 0:
		return " "
	case c.Rune < 0x80:
		return asciiText[c.Rune]
	}
	s, ok := b.runes[c.Rune]
	if !ok {
		if b.runes == nil {
			b.runes = make(map[uint32]string, 32)
		}
		s = string(rune(c.Rune))
		b.runes[c.Rune] = s
	}
	return s
}

var asciiText = func() (t [0x80]string) {
	for i := range t {
		t[i] = string(rune(i))
	}
	t[0] = " "
	return t
}()

// Beneath is the background of a cell drawn on whatever is under the kit
// frame, such as the lower half of a lip. The compositor fills it from the
// cell it covers.
var Beneath color.Color = beneath{}

type beneath struct{}

func (beneath) RGBA() (r, g, b, a uint32) { return 0, 0, 0, 0 }

// Blit copies src into lines with its top left corner at x, y. Cells that
// fall outside lines are dropped. A cell with a zero rune is clear: it
// becomes the zero cell, so the compositor keeps what is under it. A lip
// half block on the default background takes Beneath as its background.
func (b *Blitter) Blit(lines []uv.Line, x, y int, src *cell.Buffer) {
	for row := range src.H {
		ly := y + row
		if ly < 0 || ly >= len(lines) {
			continue
		}
		line := lines[ly]
		for col, c := range src.Row(row) {
			lx := x + col
			if lx < 0 || lx >= len(line) {
				continue
			}
			dst := &line[lx]
			switch {
			case c.Width == 0:
				*dst = uv.Cell{Style: b.style(src.Tab, c.Style)}
				continue
			case c.Rune == 0 && c.Flags == 0:
				*dst = uv.Cell{}
				continue
			}
			*dst = uv.Cell{Content: b.text(src.Tab, c), Style: b.style(src.Tab, c.Style), Width: int(c.Width)}
			if (c.Rune == '▀' || c.Rune == '▄') && c.Flags == 0 && dst.Style.Bg == nil {
				dst.Style.Bg = Beneath
			}
		}
	}
}

// CellColor converts a chrome colour to a cell colour. A colour with no
// alpha, or none at all, is the terminal default.
func CellColor(c color.Color) cell.Color {
	switch v := c.(type) {
	case nil:
		return cell.Default
	case ansi.BasicColor:
		return cell.ANSI(uint8(v))
	case ansi.IndexedColor:
		return cell.Index(uint8(v))
	}
	r, g, b, a := c.RGBA()
	if a == 0 {
		return cell.Default
	}
	return cell.RGB(uint8(r>>8), uint8(g>>8), uint8(b>>8))
}

// Color converts a cell colour to the colour the compositor draws.
func Color(c cell.Color) color.Color {
	v := uint32(c)
	switch v >> 24 {
	case 1:
		return ansi.BasicColor(v & 15)
	case 2:
		return ansi.IndexedColor(v & 0xff)
	case 3:
		return ansi.RGBColor{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v)}
	}
	return nil
}
