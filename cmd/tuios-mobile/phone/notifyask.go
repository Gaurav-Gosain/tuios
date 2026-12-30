package phone

import (
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

func (a *App) unasked(set Settings) bool {
	return !set.NotifyAsked && a.Hooks.AskNotify != nil && a.Hooks.NotifyBlocked != nil && a.Hooks.NotifyBlocked()
}

func (a *App) askNotify() {
	if set := a.Settings(); set.OnlyTerminals || set.NotifyAsked || a.Hooks.AskNotify == nil {
		return
	}
	a.setSettings(func(set *Settings) { set.NotifyAsked = true })
	a.Hooks.AskNotify()
}

func (a *App) notifyLater() {
	a.setSettings(func(set *Settings) { set.NotifyLater, set.Notifications, set.NoLiveCard = true, false, true })
	a.say("You can turn this on in Settings.", nil)
}

func (a *App) notifyOffer() {
	ui.Show(func() bool {
		a.on()
		set, b := a.Settings(), a.inbox.Get()
		return set.Notifies() && !set.NotifyLater && a.unasked(set) && len(b.Working)+len(questions(b)) > 0
	}, func() {
		column(cardStyle, s.MarginTop(8), s.Padding(18), s.Gap(14), s.NoShrink(true)).Children(func() {
			txt("Get a message when an agent needs you?", font.Name, tone.Text)
			row(s.Gap(12), s.Wrap(true)).Children(func() {
				for _, b := range []struct {
					label string
					k     look
					do    func()
				}{{"Not now", lookQuiet, a.notifyLater}, {"Turn on", lookPlain, a.askNotify}} {
					button(b.label, b.k, b.do).Style(s.Grow(1), s.Basis(func() s.Length { return s.Px(a.pill(b.label)) }))
				}
			})
		})
	})
}
