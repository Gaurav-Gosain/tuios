package phone

import "github.com/Gaurav-Gosain/mygo/v2/ui"

func (a *App) BarVisibility() (float32, bool, bool) {
	t := a.talkHere()
	return ui.Untrack(t.bars.fades), t.plans.Peek(), t.waits.Peek()
}
