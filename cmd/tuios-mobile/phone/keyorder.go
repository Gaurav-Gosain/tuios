//go:build mygo0

package phone

import (
	"slices"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
)

const orderRow = 56

func (a *App) barOrder() []termview.BarKey {
	keys := slices.DeleteFunc(slices.Clone(a.bar), arrowEntry)
	place := func(k termview.BarKey) int {
		if i := slices.Index(a.Set.KeyOrder, k.Entry); i >= 0 {
			return i
		}
		return len(a.Set.KeyOrder)
	}
	slices.SortStableFunc(keys, func(x, y termview.BarKey) int { return place(x) - place(y) })
	return keys
}

func (a *App) moveKey(from, to int) {
	keys := a.barOrder()
	if from < 0 || from >= len(keys) || to < 0 || to > len(keys) || to == from || to == from+1 {
		return
	}
	k := keys[from]
	keys = slices.Insert(keys, to, k)
	if to < from {
		from++
	}
	keys = slices.Delete(keys, from, from+1)
	order := make([]string, len(keys))
	for i, k := range keys {
		order[i] = k.Entry
	}
	a.Set.KeyOrder = order
	a.save()
}

func (a *App) keyOrder(c *ui.Context, s *Style) {
	head := ui.Row(c.Key("order")).Padding(14, 16).AlignItems(ui.Center).Label("Key order")
	open := ui.Local(head, "expanded", func() bool { return false })
	s.press(head)
	if head.Clicked() {
		*open = !*open
	}
	head.Children(func() {
		s.Txt(c, "Key order", s.Type.RowName, s.Text).Grow(1)
		icon := "chevron-down"
		if *open {
			icon = "chevron-up"
		}
		Icon(c, icon, 18, s.Text2)
	})
	if !*open {
		return
	}
	a.note(c, s, "Hold a key and drag it to its new place, or use the arrows. The first key is at the left of the key bar.")
	keys := a.barOrder()
	a.orderList.Reorder = func(rows []int, to int) { a.moveKey(rows[0], to) }
	a.orderList.Key = func(i int) any { return keys[i].Entry }
	a.orderList.Label = func(i int) string { return barLabel(keys[i]) }
	ui.List(c.Key("order-keys"), &a.orderList, len(keys), func(i int) {
		a.orderKey(c, s, keys[i], i, len(keys))
	}).Height(orderRow * float32(len(keys))).Shrink(0)
	if a.Set.KeyOrder != nil && s.Pill(c.Key("order-reset"), "Reset the order", btnSecondary, 48).AlignSelf(ui.Start).Margin(8, 16, 14, 16).Clicked() {
		a.Set.KeyOrder = nil
		a.save()
	}
}

func (a *App) orderKey(c *ui.Context, s *Style, k termview.BarKey, i, n int) {
	label := barLabel(k)
	ui.Row(c).Height(orderRow).Background(s.Raised).PaddingX(16).Gap(4).AlignItems(ui.Center).Children(func() {
		ui.Row(c).Height(36).MinWidth(58).PaddingX(12).Radius(appui.KeyRadius).Center().Background(s.Fill).Children(func() {
			s.Txt(c, label, fontKey, s.Text).SingleLine()
		})
		ui.Box(c).Grow(1)
		step := func(icon, name string, off bool, to int) {
			ink := s.Text2
			if off {
				ink = s.Text3
			}
			b := ui.ButtonBase(c.Key(icon)).Size(44, 44).Center().Radius(22).Label(name).Disabled(off).DimDisabled(off).Children(func() { Icon(c, icon, 18, ink) })
			s.press(b)
			if b.Clicked() && !off {
				a.moveKey(i, to)
			}
		}
		step("arrow-up", "Move "+label+" up", i == 0, i-1)
		step("arrow-down", "Move "+label+" down", i == n-1, i+2)
	})
}
