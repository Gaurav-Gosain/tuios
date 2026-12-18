package kitlook

import (
	"image/color"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"tuios.dev/cell"
	"tuios.dev/ui/token"
)

func rgb(r, g, b uint8) color.Color { return color.RGBA{r, g, b, 0xff} }

func TestThemeKeepsChromeColours(t *testing.T) {
	p := chromekit.Palette{
		Canvas: rgb(10, 10, 12), Panel: rgb(20, 20, 24), Surface: rgb(30, 30, 36),
		RowSel: rgb(40, 50, 70), RowSelQuiet: rgb(36, 40, 50), Hover: rgb(34, 34, 40),
		Fg: rgb(230, 230, 230), FgDim: rgb(170, 170, 170), FgMute: rgb(110, 110, 110),
		Accent: rgb(122, 162, 247), Success: rgb(158, 206, 106), Warning: rgb(224, 175, 104),
		Warn: rgb(247, 118, 142), Info: rgb(125, 207, 255),
	}
	f := Theme(p)
	if f != Theme(p) {
		t.Fatal("Theme did not keep its result for the same palette")
	}
	for _, c := range []struct {
		g    token.Ground
		s    token.State
		want color.Color
	}{
		{token.Overlay, 0, p.Surface},
		{token.Raised, 0, p.Panel},
		{token.Overlay, token.Selected, p.RowSelQuiet},
		{token.Overlay, token.Selected | token.Focused, p.RowSel},
		{token.Overlay, token.Hover, p.Hover},
	} {
		got, _ := f.Fill(c.g, c.s).Bg.RGB()
		if want := token.RGBOf(c.want); got != want {
			t.Errorf("fill %v/%v = %v, want %v", c.g, c.s, got, want)
		}
	}
	if got, _ := f.Ink(token.Overlay, 0).Fg.Color.RGB(); got != token.RGBOf(p.Fg) {
		t.Errorf("ink = %v, want %v", got, token.RGBOf(p.Fg))
	}
}

func TestBlitConvertsCells(t *testing.T) {
	tab := cell.NewTable()
	buf := cell.NewBuffer(4, 1, tab)
	st := tab.Style(cell.Style{Fg: cell.RGB(1, 2, 3), Bg: cell.Index(17), Attrs: cell.Bold})
	buf.Set(0, 0, cell.Cell{Rune: 'a', Style: st, Width: 1})
	buf.Set(1, 0, cell.Cell{Rune: 0x4e16, Style: st, Width: 2})
	buf.Set(3, 0, tab.TextCell("é", 1, 0))
	lines := []uv.Line{make(uv.Line, 6)}
	var b Blitter
	b.Blit(lines, 1, 0, buf)
	l := lines[0]
	if l[1].Content != "a" || l[1].Style.Fg != (ansi.RGBColor{R: 1, G: 2, B: 3}) ||
		l[1].Style.Bg != ansi.IndexedColor(17) || l[1].Style.Attrs != uint8(cell.Bold) {
		t.Fatalf("cell 1 = %+v", l[1])
	}
	if l[2].Content != "世" || l[2].Width != 2 || l[3].Width != 0 || l[3].Content != "" {
		t.Fatalf("wide cell = %+v %+v", l[2], l[3])
	}
	if l[4].Content != "é" {
		t.Fatalf("cluster = %q", l[4].Content)
	}
	clear := cell.NewBuffer(2, 1, tab)
	clear.Fill(cell.Rect{W: 2, H: 1}, cell.Cell{Width: 1})
	clear.Set(1, 0, cell.Cell{Rune: '▀', Width: 1, Style: tab.Style(cell.Style{Fg: cell.RGB(9, 9, 9)})})
	under := []uv.Line{{uv.Cell{Content: "x", Width: 1}, uv.Cell{Content: "y", Width: 1}}}
	b.Blit(under, 0, 0, clear)
	if !under[0][0].IsZero() || under[0][1].Style.Bg != Beneath {
		t.Fatalf("clear cell = %+v, lip = %+v", under[0][0], under[0][1])
	}
	if n := testing.AllocsPerRun(100, func() { b.Blit(lines, 1, 0, buf) }); n != 0 {
		t.Fatalf("warm Blit allocates %v times", n)
	}
}
