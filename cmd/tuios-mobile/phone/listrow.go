//go:build mygo0

package phone

import (
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

func (s *Style) listRow(c *ui.Context, row ui.Element, sel, last bool, lead func(under ui.Color), body func()) ui.Element {
	under := s.Ground
	if sel {
		under = over(s.Sel, s.Ground)
	}
	el := row.Row().Gap(12).Margin(0, -rowInset).Padding(rowInset, rowInset, 0, rowInset).Radius(appui.PhoneSelRadius).AlignItems(ui.Start).Children(func() {
		lead(under)
		ui.Column(c).Grow(1).Basis(0).Gap(2).Children(func() {
			body()
			ui.Box(c).Height(rowInset)
			if !sel && !last {
				s.Hairline(c, 0)
			}
		})
	})
	switch {
	case sel:
		el.Background(s.Sel)
		if !s.Dark {
			el.Shadow(0, 4, 14, -4, ui.RGBA(20, 20, 30, 0.10))
		}
	case el.Pressed():
		el.Background(s.Fill)
	}
	return el
}

const rowInset = 12

func over(top, base ui.Color) ui.Color {
	mix := func(t, b uint8) uint8 {
		return uint8((int(t)*int(top.A) + int(b)*(255-int(top.A))) / 255)
	}
	return ui.Color{R: mix(top.R, base.R), G: mix(top.G, base.G), B: mix(top.B, base.B), A: 255}
}

func (s *Style) iconTile(c *ui.Context, icon string, dot *ui.Color, under ui.Color) {
	ui.Box(c).Size(appui.PhoneTile, appui.PhoneTile).Radius(appui.TileRadius(appui.PhoneTile)).Background(s.Fill2).Center().Shrink(0).Children(func() {
		Icon(c, icon, 16, s.Text2)
		if dot != nil {
			ui.Box(c).Absolute().Top(-3).Right(-3).Size(12, 12).Radius(6).Background(*dot).Border(2, under)
		}
	})
}

func (s *Style) press(b ui.Element) {
	if b.Pressed() {
		b.Opacity(0.7)
	}
}
