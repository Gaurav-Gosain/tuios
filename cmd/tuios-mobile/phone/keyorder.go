package phone

import (
	"slices"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
)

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
	a.setSettings(func(set *Settings) { set.KeyOrder = order })
}

func (a *App) keyOrder() {
	open := ui.NewSignal(false)
	tap("Key order", func() { open.Set(!open.Peek()) }).Expanded(open).Style(s.Direction(s.Horizontal), s.MinHeight(56), s.Padding(10, 18), s.Align(s.Center), s.Gap(12)).Children(func() {
		txt("Key order", font.Name, tone.Text).Style(s.Grow(1), s.Basis(0))
		ui.Show(open, func() { Icon("chevron-up", 18, tone.Text2) }, func() { Icon("chevron-down", 18, tone.Text2) })
	})
	size := textSize(keyFont)
	high := func() float32 { return max(56, size()*keyFont.Line/keyFont.Size+36) }
	ui.Show(open, func() {
		txt("Hold a key and drag it to its new place, or use the arrows. The first key is at the left of the key bar. In the bar, hold a key such as Ctrl for more keys.", font.Line, tone.Text2).Style(s.Padding(0, 18, 10, 18))
		keys := ui.NewMemoFunc(func() []termview.BarKey {
			a.on()
			return a.barOrder()
		}, slices.Equal)
		l := ui.List(keys, barEntry, func(k termview.BarKey, _ ui.ListRow) { a.orderKey(k, keys) })
		l.RowHeight(ui.Untrack(high)).RowLabel(barLabel).MoveAnimation(ui.Snappy).
			Reorder(func(rows []int, to int) { a.moveKey(rows[0], to) }).
			Style(s.Height(func() float32 { return high() * float32(len(keys.Get())) }), s.NoShrink(true))
		ui.Watch(high, func(now, _ float32) { l.RowHeight(now) })
		ui.Show(func() bool {
			a.on()
			return a.Settings().KeyOrder != nil
		}, func() {
			row(s.Padding(8, 18, 14, 18)).Children(func() {
				button("Reset the order", lookPlain, func() { a.setSettings(func(set *Settings) { set.KeyOrder = nil }) })
			})
		})
	})
}

func (a *App) orderKey(k termview.BarKey, keys *ui.Memo[[]termview.BarKey]) {
	label := barLabel(k)
	if a.terminalsOnly() && k.Entry == actionInbox {
		label = "Sessions"
	}
	at := func() int {
		return slices.IndexFunc(keys.Get(), func(o termview.BarKey) bool { return o.Entry == k.Entry })
	}
	step := func(icon, name string, off func() bool, by int) {
		tap(name, func() { i := ui.Untrack(at); a.moveKey(i, i+by) }).Disabled(off).Style(s.Size(s.Px(touch)), s.Radius(22), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			Icon(icon, 18, tone.Text2)
		})
	}
	row(s.Width(s.Fill), s.Height(s.Fill), s.PaddingX(18), s.Gap(4)).Children(func() {
		ui.Box().Style(s.MinHeight(36), s.MinWidth(58), s.PaddingX(12), s.Radius(appui.KeyRadius), s.Align(s.Center), s.Justify(s.Center), s.Background(tone.Fill)).Children(func() {
			line(label, keyFont, tone.Text)
		})
		ui.Box().Style(s.Grow(1))
		step("arrow-up", "Move "+label+" up", func() bool { return at() == 0 }, -1)
		step("arrow-down", "Move "+label+" down", func() bool { return at() == len(keys.Get())-1 }, 2)
	})
}
