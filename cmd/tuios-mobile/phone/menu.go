package phone

import (
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

func popupStyle() s.Attr {
	return s.Of(s.Radius(20), s.Padding(4), s.MinWidth(248), s.BorderWidth(1), s.BorderColor(tone.Line), raisedStyle, grows())
}

func popupItemStyle() s.Attr {
	return s.Of(s.MinHeight(48), s.Padding(8, 12), s.Radius(16), s.Font(UIFont), s.FontWeight(500), s.FontSize(ui.Untrack(textSize(font.Name))))
}

type choice struct {
	icon, label string
	gap         bool
	danger      bool
	run         func()
}

func (a *App) menu(label string, look s.Attr, choices func() []choice) {
	el := tap(fixed(label), nil).KeepFocus().Style(s.MinWidth(touch), s.MinHeight(touch), s.NoShrink(true), look).Children(func() { Icon("ellipsis", 21, tone.Text2) })
	pops(el, func(m *ui.Menu) {
		var page menuPage
		var group []menuRow
		for _, x := range choices() {
			if x.gap {
				page.add(group...)
				group = nil
			}
			group = append(group, menuRow{icon: x.icon, name: x.label, danger: x.danger, run: x.run})
		}
		page.add(group...)
		page.menu(m)
	})
}

func (a *App) conversationMenu(t *talk, look s.Attr, choices func() []choice) {
	el := tap("Conversation menu", nil).KeepFocus().Style(look).Children(func() { Icon("ellipsis", 21, tone.Text2) })
	open := ui.NewSignal(false)
	m := el.MenuBase(open)
	var writing, opening bool
	el.ObserveInput(func(e ui.InputEvent) {
		switch e.Kind {
		case ui.InputPointerDown:
			opening = e.Pointer == ui.PointerTouch
			writing = opening && a.writing.Peek()
		case ui.InputPointerUp:
			opening = false
		case ui.InputKeyDown:
			writing = false
		}
	}).OnHover(func(inside bool) {
		if opening && !inside {
			opening = false
			m.Close()
		}
	})
	m.Popup(func(panel ui.Element) {
		a.talkMenu.Set(true)
		ui.OnCleanup(func() { a.talkMenu.Set(false) })
		if writing {
			t.focus.Update(func(n int) int { return n + 1 })
		}
		panel.Style(s.Overflow(s.Scroll), popupStyle())
		var pressed bool
		cancel := func() {
			if pressed {
				pressed = false
				m.Close()
				el.AutoFocus(ui.FocusOptions{PreventScroll: true})
			}
		}
		c := ui.Current()
		ui.Watch(c.SafeArea().Get, func(_, _ ui.Insets) { cancel() })
		ui.Watch(c.Size().Get, func(_, _ ui.Size) { cancel() })
		for i, x := range choices() {
			if i > 0 {
				hairline(44)
			}
			item := m.Item().Label(x.label).FocusRing(false).OnClick(func() {
				if !writing {
					el.Focus(ui.FocusOptions{PreventScroll: true})
				}
				x.run()
			})
			item.OnPointer(func(e ui.PointerEvent) {
				switch e.Kind {
				case ui.PointerPress:
					pressed = true
				case ui.PointerCancel, ui.PointerRelease:
					pressed = false
				}
			}).DragAxis(s.Horizontal)
			item.OnHover(nil).OnPointerMove(func(_, _ float32) {
				if !writing && !item.Focused() {
					item.Focus(ui.FocusOptions{PreventScroll: true})
				}
			})
			item.Style(popupItemStyle(), s.Focused(s.Background(tone.Fill2)))
			item.Children(menuRow{icon: x.icon, name: x.label}.inMenu)
		}
	}, ui.Placement{EdgeMargin: liftEdge, Offset: 4})
}
