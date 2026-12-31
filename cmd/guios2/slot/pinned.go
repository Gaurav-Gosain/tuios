package slot

import (
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
)

// PinnedHeight is the height of the header of the picture in picture.
const PinnedHeight = 32

var pinnedHeader = s.Of(s.Direction(s.Horizontal), s.Height(PinnedHeight), s.Padding(0, PinnedHeight, 0, 12), s.Gap(7),
	s.Align(s.Center), s.NoShrink(true), s.BorderWidth(0, 0, 1, 0), s.BorderColor(theme.Line), s.Background(theme.PaneHdr))

// PinnedHeader is the header of the picture in picture of p: its mark and name.
func PinnedHeader(p *store.Pane, st *store.Store, name func() string) {
	ui.Row().Style(pinnedHeader).Children(func() {
		tile(Pane{Pane: p, Store: st})
		ui.Text(name).Style(title, s.FontSize(13), s.TextColor(theme.Text))
	})
}

// BoxHeader is the header of the scratch box: its name, and a button that hides
// it.
func BoxHeader(name string, hide func()) {
	ui.Row().Style(pinnedHeader, s.Padding(0, 5, 0, 16), s.BorderWidth(0), s.Background(theme.Base)).Children(func() {
		ui.Text(name).Style(title, s.FontSize(13), s.TextColor(theme.Text2), s.Grow(1))
		ui.ButtonBase().Style(button, s.Width(24), s.Height(24)).
			KeepFocus().Label("Hide the scratch terminal").Tooltip("Hide the scratch terminal").OnClick(hide).Children(func() {
			ui.Icon(closeIcon).Style(buttonIcon)
		})
	})
}

// PinnedClose is the button of the picture in picture that takes it away.
func PinnedClose(fn func()) {
	ui.ButtonBase().Style(button, s.Position(s.Absolute), s.Top(4), s.Right(5), s.Width(24), s.Height(24)).
		KeepFocus().Label("Unpin this pane").Tooltip("Unpin this pane").OnClick(fn).Children(func() {
		ui.Icon(closeIcon).Style(buttonIcon)
	})
}
