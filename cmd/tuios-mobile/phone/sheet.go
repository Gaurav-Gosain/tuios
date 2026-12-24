package phone

import (
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/mygo/v2/ui/mobile"
)

// sheet shows content over the screen while open is true: a panel from the
// bottom on a phone, a dialog on a tablet. Back, a touch outside and the button
// at its top right close it. tall is the part of a phone's window it takes.
func (a *App) sheet(open *ui.Signal[bool], title string, tall float32, content func()) {
	a.sheetAs(open, title, fixed(title), tall, content)
}

// sheetAs is a sheet whose title follows signals. label is its name for screen
// readers.
func (a *App) sheetAs(open *ui.Signal[bool], label string, title func() string, tall float32, content func()) {
	shown := func(wide bool) *ui.Signal[bool] {
		on := ui.NewSignal(false)
		ui.Watch(func() bool { return open.Get() && a.wide() == wide }, func(v, _ bool) { on.Set(v) })
		ui.Watch(on.Get, func(v, was bool) {
			if was && !v && a.isWide() == wide {
				open.Set(false)
			}
		})
		return on
	}
	body := func() {
		column(s.Padding(8, margin, 24, margin), s.Gap(16)).Children(func() {
			row(s.Gap(12)).Children(func() {
				txt(title, font.Sheet, tone.Text).Role(ui.RoleHeading).Style(s.Grow(1), s.Basis(0))
				iconButton("x", "Close", func() { open.Set(false) })
			})
			content()
		})
	}
	mobile.Sheet(shown(false), mobile.SheetOptions{Detents: []float32{tall}, Background: tone.Sheet, Label: label}, func() {
		ui.ScrollView().Style(s.Grow(1), s.Basis(0)).Children(body)
	})
	size := ui.Current().Size()
	ui.Dialog(shown(true), func(panel ui.Element) {
		panel.Label(label).Style(columnStyle, s.Width(560), s.MaxHeight(func() s.Length { return s.Px(size.Get().Height * 0.86) }), s.Padding(16, 4, 0, 4), s.Radius(28), s.Background(tone.Sheet)).Children(func() {
			ui.ScrollView().Style(s.Shrink(1)).Children(body)
		})
	})
}
