package phone

import (
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

const keyboardGone = 250 * time.Millisecond

func (a *App) keyboardUp() bool { return ui.Current().SafeArea().Get().Bottom >= keyboardRoom }

func (a *App) watchKeyboard() {
	c := ui.Current()
	stop := func() {
		if v := a.term.typing; v != nil && v.keys.Focused() {
			v.focus()
			return
		}
		c.Blur()
	}
	ui.Watch(a.away.Get, func(away, _ bool) {
		if away {
			stop()
		}
	})
	ui.Watch(a.keyboardUp, func(up, was bool) {
		if up || !was {
			return
		}
		c.After(keyboardGone, func() {
			if !ui.Untrack(a.keyboardUp) && c.FocusTakesText() {
				stop()
			}
		})
	})
}
