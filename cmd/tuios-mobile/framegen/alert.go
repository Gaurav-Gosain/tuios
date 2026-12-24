//go:build mygo0

package main

import (
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func alertShots() []shot {
	open := func(i int) func(a *phone.App, f *fixture) {
		return func(a *phone.App, f *fixture) {
			f.prompt = dc.Prompt{Found: true, PromptID: "p1", Actions: []string{"choose", "text"}, Options: []dc.PromptOption{
				{N: 1, Label: "Quarantine the test now"}, {N: 2, Label: "Fix the race in upload/queue.go"}}}
			it := f.machines[0].State.Items[i]
			a.OpenAlert(phone.Row{Machine: "devbox", Item: &it})
		}
	}
	settings := func(blocked bool) func(a *phone.App, f *fixture) {
		return func(a *phone.App, f *fixture) {
			a.Hooks.PushStatus = func() string { return "Pushes come through ntfy from devbox, laptop." }
			a.Hooks.NotifyBlocked = func() bool { return blocked }
			a.Hooks.NotifySettings = func() {}
			a.Set.PushClosed, a.Set.NotifyAsked = true, true
			a.SetTab(phone.TabSettings)
		}
	}
	end := func(tt *ui.Tester) { tt.Wheel(200, 300, 0, 420) }
	var out []shot
	each := func(name string, prep func(a *phone.App, f *fixture), act func(tt *ui.Tester)) {
		for _, size := range sizes {
			out = append(out, shot{name: "alert-" + name + "-" + size.name, w: size.w, h: size.h, zoom: size.zoom, prep: prep, act: act})
		}
	}
	each("tap-approval", open(0), nil)
	each("tap-question", open(1), nil)
	each("closed", func(a *phone.App, f *fixture) {
		a.OpenAlert(phone.Row{Machine: "devbox", Item: &dc.AttentionItem{ID: "gone"}})
	}, nil)
	each("connecting", func(a *phone.App, f *fixture) {
		f.machines[0].Status.State, f.machines[0].State = dc.TransportConnecting, appui.State{}
		a.OpenAlert(phone.Row{Machine: "devbox", Item: &dc.AttentionItem{ID: "1"}})
	}, nil)
	each("settings", settings(false), end)
	each("blocked", settings(true), end)
	return out
}
