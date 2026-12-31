package hosts

import (
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
)

var (
	panel   = s.Of(s.Width(420), s.Padding(20), s.Gap(12), s.Radius(12))
	title   = s.Of(s.FontSize(15), s.FontWeight(s.Semibold))
	help    = s.Of(s.FontSize(12.5), s.LineHeight(1.4), s.Width(s.Fill))
	field   = s.Of(s.Height(32), s.Padding(0, 10), s.Radius(8), s.FontSize(13), s.Width(s.Fill), s.BorderWidth(1), s.BorderColor(theme.Line), s.Focused(s.BorderColor(s.Palette.Accent)))
	errText = s.Of(s.FontSize(12), s.LineHeight(1.35), s.Width(s.Fill))
	buttons = s.Of(s.Direction(s.Horizontal), s.Gap(8), s.Justify(s.End), s.Align(s.Center), s.Width(s.Fill))
	button  = s.Of(s.Height(30), s.Padding(0, 14), s.Radius(8), s.Align(s.Center), s.FontSize(13), s.FontWeight(s.Medium), s.SingleLine(true), s.Cursor(s.CursorPointer))
	spinner = s.Of(s.Width(14), s.Height(14))
)

// AddDialog asks for the address and the name of a machine to link while
// open is true. It closes when the machine is linked and shows the error
// when it is not.
func AddDialog(m *Model, open *ui.Signal[bool]) {
	ui.Dialog(open, func(p ui.Element) {
		p.Style(panel, s.Background(theme.Raised), theme.SoftShadow())
		addr := ui.NewSignal("")
		nameSig := ui.NewSignal("")
		failed := ui.NewSignal("")
		busy := ui.NewSignal(false)
		add := func() {
			if busy.Peek() {
				return
			}
			busy.Set(true)
			failed.Set("")
			m.Add(nameSig.Peek(), addr.Peek(), func(err error) {
				busy.Set(false)
				if err != nil {
					failed.Set(err.Error())
					return
				}
				open.Set(false)
			})
		}
		ui.Text(locales.SetHostAdd()).Style(title, s.TextColor(theme.Text))
		ui.Text(locales.SetHostAddDetail()).Style(help, s.TextColor(theme.Text3))
		ui.TextInputBase(addr).Placeholder(locales.SetHostAddressPlaceholder()).OnSubmit(add).
			Style(field, s.Background(theme.Well), s.TextColor(theme.Text)).Label(locales.SetHostAddressPlaceholder()).AutoFocus()
		ui.TextInputBase(nameSig).Placeholder(func() string { return locales.SetHostNamePlaceholder(DefaultName(addr.Get())) }).OnSubmit(add).
			Style(field, s.Background(theme.Well), s.TextColor(theme.Text)).Label(func() string { return locales.SetHostNamePlaceholder(DefaultName(addr.Get())) })
		ui.Show(func() bool { return failed.Get() != "" }, func() {
			ui.Text(failed.Get).Style(errText, s.TextColor(theme.Err)).Selectable()
		})
		ui.Row().Style(buttons).Children(func() {
			ui.Show(busy.Get, func() { ui.Spinner().Style(spinner) })
			ui.Row().Style(button, s.Background(theme.Fill), s.TextColor(theme.Text)).Focusable().Role(ui.RoleButton).Label(locales.CommonCancel()).
				OnClick(func() { open.Set(false) }).Children(func() { ui.Text(locales.CommonCancel()) })
			ui.Row().Style(button, s.Background(theme.Accent), s.TextColor(theme.AccentInk)).Focusable().Role(ui.RoleButton).Label(locales.CommonAdd()).
				OnClick(add).Children(func() { ui.Text(locales.CommonAdd()) })
		})
	})
}
