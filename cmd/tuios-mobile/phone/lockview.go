package phone

import (
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

func (a *App) lockCards(on *ui.Signal[bool]) {
	c := ui.Current()
	show := setting(a, func(x Settings) int { return int(x.Lock.Show) }, func(x *Settings, v int) { x.Lock.Show = LockShow(v) })
	allow := setting(a, func(x Settings) bool { return x.Lock.Allow }, func(x *Settings, v bool) { x.Lock.Allow = v })
	ui.Show(on.Get, func() {
		section("On the lock screen", "")
		card(func() {
			choose("What it shows", "", show, "Who asks", "Everything", "Nothing")
			txt(func() string {
				switch LockShow(show.Get()) {
				case LockFull:
					return "The lock screen shows the question and its answers."
				case LockNothing:
					return "Questions show after you unlock this device."
				}
				return "The lock screen shows which agent asks, and what kind of question it is. You can reject a request there."
			}, font.Line, tone.Text2).Style(s.Padding(0, 18, 16, 18))
			ui.Show(func() bool { return LockShow(show.Get()) == LockFull }, func() {
				hairline(18)
				toggle("Answer without an unlock", "One touch on a locked screen allows a request. Each person who holds this device can then do that.", allow)
			})
		})
	})
	if !a.Hooks.LiveCard {
		return
	}
	work := setting(a, func(x Settings) bool { return !x.NoLiveCard }, func(x *Settings, v bool) { x.NoLiveCard = !v })
	ui.Watch(work.Get, func(now, was bool) {
		if now && !was {
			c.Post(func() {
				if a.Settings().NotifyAsked || a.Hooks.AskNotify == nil {
					return
				}
				a.setSettings(func(set *Settings) { set.NotifyAsked = true })
				a.Hooks.AskNotify()
			})
		}
	})
	section("While you do something else", "")
	column(cardStyle, s.MarginBottom(24)).Children(func() {
		toggle("Agents at work", "One card shows the agents that you started or looked at, until their work ends.", work)
	})
}
