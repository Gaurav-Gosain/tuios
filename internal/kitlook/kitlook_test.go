package kitlook

import (
	"image/color"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"tuios.dev/cell"
	"tuios.dev/ui"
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
	f := Theme(&p)
	if f != Theme(&p) {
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
	buf.Set(3, 0, tab.TextCell("é", 1, 0))
	to := cell.NewTable()
	dst := cell.NewBuffer(6, 1, to)
	var b Blitter
	b.Blit(dst, 1, 0, buf)
	l := dst.Row(0)
	if l[1].Rune != 'a' || to.StyleOf(l[1].Style) != tab.StyleOf(st) {
		t.Fatalf("cell 1 = %+v, style %+v", l[1], to.StyleOf(l[1].Style))
	}
	if l[2].Rune != 0x4e16 || l[2].Width != 2 || l[3].Width != 0 {
		t.Fatalf("wide cell = %+v %+v", l[2], l[3])
	}
	if l[4].Rune != 'é' {
		t.Fatalf("cluster = %+v", l[4])
	}
	clear := cell.NewBuffer(2, 1, tab)
	clear.Fill(cell.Rect{W: 2, H: 1}, cell.Cell{Width: 1})
	clear.Set(1, 0, cell.Cell{Rune: '▀', Width: 1, Style: tab.Style(cell.Style{Fg: cell.RGB(9, 9, 9)})})
	under := cell.NewBuffer(2, 1, to)
	b.Blit(under, 0, 0, clear)
	if u := under.Row(0); u[0] != (cell.Cell{}) || u[1].Flags&FlagBeneath == 0 {
		t.Fatalf("clear cell = %+v, lip = %+v", u[0], u[1])
	}
	if n := testing.AllocsPerRun(100, func() { b.Blit(dst, 1, 0, buf) }); n != 0 {
		t.Fatalf("warm Blit allocates %v times", n)
	}
}

func TestAFieldShowsOnAPanelOfItsOwnTone(t *testing.T) {
	p := chromekit.Palette{
		Canvas: rgb(26, 27, 38), Panel: rgb(37, 38, 53), Surface: rgb(37, 38, 53),
		RowSel: rgb(53, 60, 88), RowSelQuiet: rgb(48, 52, 76), Hover: rgb(44, 46, 62),
		Fg: rgb(192, 202, 245), FgDim: rgb(170, 170, 170), FgMute: rgb(110, 110, 110),
		Accent: rgb(122, 162, 247), Success: rgb(158, 206, 106), Warning: rgb(224, 175, 104),
		Warn: rgb(247, 118, 142), Info: rgb(125, 207, 255),
	}
	th := Theme(&p)
	f := ui.NewFrame(4, 1, th)
	field, panel := th.Fill(f.Well(token.Overlay), 0).Bg, th.Fill(token.Overlay, 0).Bg
	if !th.Distinct(field, panel) {
		t.Fatalf("the field %v has the tone of its panel %v", field, panel)
	}
}
