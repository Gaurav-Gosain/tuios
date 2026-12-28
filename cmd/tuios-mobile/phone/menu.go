package phone

import (
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

// choice is a line of a menu.
type choice struct {
	icon, label string
	// gap puts a line before the choice.
	gap    bool
	danger bool
	run    func()
}

// menu is a round button with three dots that opens a menu. choices is asked
// each time the menu opens. Back and a touch outside close it. The button leaves
// the text focus where it is, so that the keyboard stays.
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
		panel.Style(s.Overflow(s.Scroll), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(18), s.Padding(6), s.MinWidth(248), raisedStyle, grows())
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
		for _, x := range choices() {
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
			item.Style(s.MinHeight(46), s.Padding(5, 14), s.Radius(12), s.Font(UIFont), s.FontSize(ui.Untrack(textSize(font.Name))), s.Focused(s.Background(tone.Fill2)))
			item.Children(menuRow{icon: x.icon, name: x.label}.inMenu)
		}
	}, ui.Placement{EdgeMargin: liftEdge, Offset: 4})
}
