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
// each time the menu opens. Back and a touch outside close it.
func (a *App) menu(label string, look s.Attr, choices func() []choice) {
	open := ui.NewSignal(false)
	m := ui.MenuBase(open)
	m.Trigger.Label(label).Style(s.MinWidth(touch), s.MinHeight(touch), s.NoShrink(true), pressStyle, look).Children(func() { Icon("ellipsis", 21, tone.Text2) })
	m.Popup(func(panel ui.Element) {
		panel.Style(columnStyle, s.MinWidth(236), s.Padding(6), s.Radius(20), s.Background(tone.Sheet), s.BorderWidth(1), s.BorderColor(tone.Line2), s.Shadow(s.BoxShadow{Y: 12, Blur: 32, Color: tone.Shadow}))
		for _, x := range choices() {
			if x.gap {
				hairline(14)
			}
			fg, ic := tone.Text, tone.Text2
			if x.danger {
				fg, ic = tone.Err, tone.Err
			}
			m.Item().Label(x.label).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(13), s.MinHeight(48), s.Padding(10, 16, 10, 12), s.Radius(14), pressStyle, s.Focused(s.Background(tone.Fill))).OnClick(x.run).Children(func() {
				Icon(x.icon, 19, ic)
				txt(x.label, font.Name, fg)
			})
		}
	}, ui.Placement{Align: s.End, Offset: 8, EdgeMargin: 12, SwallowOutside: true})
}
