package dialog

import (
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
)

var (
	toastColumn = s.Of(s.Position(s.Absolute), s.Bottom(28), s.Left(0), s.Right(0), s.Align(s.Center), s.Gap(8))
	toastBox    = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.Padding(10, 16), s.Radius(10), s.MaxWidth(Width),
		s.Background(theme.Raised), s.BorderWidth(1), s.BorderColor(theme.Line2), s.TextColor(theme.Text),
		s.Shadow(s.BoxShadow{Y: 12, Blur: 32, Spread: -12, Color: s.RGBA(0, 0, 0, 0.5)}),
		s.Enter(s.Y(12), s.Opacity(0)), s.Exit(s.Y(8), s.Opacity(0)))
	toastTitle = s.Of(s.FontSize(13), s.LineHeight(1.4), s.MaxLines(3), s.Shrink(1))
	toastDesc  = s.Of(s.FontSize(12), s.TextColor(theme.Text3), s.LineHeight(1.4), s.MaxLines(3))
	toastBtn   = s.Of(s.Height(26), s.Padding(0, 10), s.Radius(6), s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(theme.AccentText),
		s.NoShrink(true), s.Hover(s.Background(s.Palette.SurfacePressed)), s.Cursor(s.CursorPointer))
)

// Toasts shows the window's toasts (Context.Toast, Context.AddToast) in
// the v3 look, centred near the foot of the window. Call it once in the
// window's view.
func Toasts() {
	ui.ToastViewportBase(func(v ui.Element) { v.Style(toastColumn) }, func(t ui.ToastParts) {
		t.Root.Style(toastBox)
		if t.Type == "error" {
			t.Root.Style(s.BorderColor(theme.Err))
		}
		ui.Column().Style(s.Gap(2), s.Shrink(1), s.MinWidth(0)).Children(func() {
			title := ui.Text(t.Title).Style(toastTitle)
			if t.Description != "" {
				title.Style(s.FontWeight(s.Medium))
				ui.Text(t.Description).Style(toastDesc)
			}
		})
		if t.Action != "" {
			t.ActionButton().Style(toastBtn).Children(func() { ui.Text(t.Action).Style(s.SingleLine(true)) })
		}
	})
}
