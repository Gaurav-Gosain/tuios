// Package toast shows short messages at the foot of the guios2 window,
// one at a time, each for a few seconds.
package toast

import (
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
)

// Shown is how long a message stays.
const Shown = 2500 * time.Millisecond

// Toasts holds the message shown.
type Toasts struct {
	text *ui.Signal[string]
	seq  int
}

// New returns toasts with no message.
func New() *Toasts { return &Toasts{text: ui.NewSignal("")} }

var (
	strip = s.Of(s.Position(s.Absolute), s.Bottom(24), s.Left(0), s.Right(0), s.Direction(s.Horizontal), s.Justify(s.Center))
	pill  = s.Of(s.Padding(8, 14), s.Radius(10), s.Background(theme.Raised), s.BorderWidth(1), s.BorderColor(theme.Line2),
		s.FontSize(12.5), s.TextColor(theme.Text), s.MaxWidth(s.Percent(60)))
)

// View shows the message, if any, in the current parent. Make it once, in
// the window's root.
func (t *Toasts) View() {
	ui.Show(func() bool { return t.text.Get() != "" }, func() {
		ui.Box().Style(strip).Children(func() {
			ui.Text(t.text.Get).Style(pill).Role(ui.RoleStatus)
		})
	})
}

// Show shows text in place of the message shown, on the UI goroutine.
func (t *Toasts) Show(text string) {
	t.seq++
	seq := t.seq
	t.text.Set(text)
	ui.Current().After(Shown, func() {
		if t.seq == seq {
			t.text.Set("")
		}
	})
}
