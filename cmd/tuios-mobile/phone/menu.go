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
