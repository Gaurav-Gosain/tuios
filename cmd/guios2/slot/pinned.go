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

// PinnedClose is the button of the picture in picture that takes it away.
func PinnedClose(fn func()) {
	ui.ButtonBase().Style(button, s.Position(s.Absolute), s.Top(4), s.Right(5), s.Width(24), s.Height(24)).
		KeepFocus().Label("Unpin this pane").Tooltip("Unpin this pane").OnClick(fn).Children(func() {
		ui.Icon(closeIcon).Style(buttonIcon)
	})
}
