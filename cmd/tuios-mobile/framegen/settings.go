package main

import (
	"log"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
)

func settingShots() []shot {
	more := func(a *phone.App, _ *phonetest.Backend) { a.SetTab(phone.TabMore) }
	open := func(rows ...string) func(*ui.Tester) {
		if len(rows) == 0 || rows[0] != "Notifications" {
			rows = append([]string{"Settings"}, rows...)
		}
		return func(tt *ui.Tester) {
			tt.Advance(time.Second)
			for _, name := range rows {
				err := tt.Click(name)
				for range 40 {
					if err == nil {
						break
					}
					tt.Scroll(ui.Point{X: 160, Y: 260}, 0, 64)
					tt.Advance(time.Second)
					err = tt.Click(name)
				}
				if err != nil {
					log.Print(err)
				}
				tt.Advance(time.Second)
			}
		}
	}
	privacy := func(tt *ui.Tester) {
		open("Notifications", "Everything")(tt)
		if item, ok := tt.AccessNamed("Everything"); ok {
			tt.Scroll(ui.Point{X: 160, Y: 260}, 0, item.UnclippedBounds.Y-240)
			tt.Advance(time.Second)
		}
	}
	device := func(blocked bool) func(*phone.Hooks) {
		return func(h *phone.Hooks) {
			h.Version = "0.14.0"
			h.PushStatus = func() string { return "Notifications come through ntfy from devbox, laptop." }
			h.NotifySettings, h.NotifyBlocked = func() {}, func() bool { return blocked }
			h.AskNotify = func() {}
			h.LiveCard = true
		}
	}
	inWords := func(h *phone.Hooks) {
		device(false)(h)
		h.CardInWords = true
		h.RaiseCard = func() {}
	}
	lowered := func(h *phone.Hooks) {
		inWords(h)
		h.CardLowered = func() bool { return true }
	}
	ended := func(act func(*ui.Tester)) func(*ui.Tester) {
		return func(tt *ui.Tester) {
			act(tt)
			for range 30 {
				tt.Scroll(ui.Point{X: 200, Y: 400}, 0, 120)
				tt.Advance(100 * time.Millisecond)
			}
			tt.Advance(time.Second)
		}
	}
	return []shot{
		{name: "settings", prep: more, act: open(), hooks: device(false)},
		{name: "key-order", prep: func(a *phone.App, b *phonetest.Backend) { more(a, b) }, act: open("Key order", "Move Ctrl up"), hooks: device(false)},
		{name: "shortcuts", prep: more, act: open("Keyboard shortcuts"), hooks: device(false)},
		{name: "notify", prep: more, act: open("Notifications", "Also while the app is closed"), hooks: device(false)},
		{name: "notify-lock", prep: more, act: privacy, hooks: device(false)},
		{name: "live-card", prep: more, act: open("Live card"), hooks: device(false)},
		{name: "live-card-end", prep: more, act: ended(open("Live card")), hooks: device(false)},
		{name: "live-card-lowered", prep: more, act: open("Live card"), hooks: lowered},
		{name: "live-card-words", prep: more, act: open("Live card"), hooks: inWords},
		{name: "live-card-words-end", prep: more, act: ended(open("Live card")), hooks: inWords},
		{name: "notify-blocked", prep: func(a *phone.App, b *phonetest.Backend) { more(a, b) }, act: open("Notifications", "Also while the app is closed"), hooks: device(true), asked: true},
		{name: "notify-offer", hooks: device(true)},
		{name: "notify-offer-idle", hooks: device(true), prep: func(_ *phone.App, b *phonetest.Backend) {
			b.Machines[0].State.Items = nil
			for i := range b.Machines[0].State.Agents {
				b.Machines[0].State.Agents[i].State = "working"
			}
		}},
	}
}
