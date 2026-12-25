package main

import (
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// menuShots are the menus of a long press, and the menus that no other shot has
// open.
func menuShots() []shot {
	on := func(t phone.Tab, prep ...func(*phonetest.Backend)) func(*phone.App, *phonetest.Backend) {
		return func(a *phone.App, b *phonetest.Backend) {
			for _, fn := range prep {
				fn(b)
			}
			a.SetTab(t)
		}
	}
	pane := func(prep ...func(*phonetest.Backend)) func(*phone.App, *phonetest.Backend) {
		return func(a *phone.App, b *phonetest.Backend) {
			for _, fn := range prep {
				fn(b)
			}
			a.Redraw()
			a.SetTab(phone.TabTerminal)
			a.Open(phone.Route{Machine: "devbox", Session: "web", Window: "w1", Title: "auth-refresh", Harness: "claude-code"}, false)
		}
	}
	late := func(b *phonetest.Backend) { b.PaneLate = 4 }
	lost := func(b *phonetest.Backend) { b.PaneErr, b.PaneWaiting = phone.Offline, 12 }
	question := func(a *phone.App, b *phonetest.Backend) {
		it := dc.AttentionItem{ID: "a1", Kind: dc.AttentionApproval, Session: "web", Window: "w1", Harness: "claude-code", Name: "auth-refresh", Summary: "approve Bash: go vet ./...", RequestID: "r1", Options: []string{"once", "always", "deny"}, Since: phonetest.Ago(0)}
		ask(b, it)
		a.OpenAlert(phone.Row{Machine: "devbox", Item: &it})
	}
	works := func(b *phonetest.Backend) {
		st := &b.Machines[0].State
		st.Items, st.Inbox = nil, appui.Inbox{}
		for i := range st.Agents {
			st.Agents[i].State = dc.AgentWorking
		}
	}
	turned := func(tt *ui.Tester) {
		at, ok := tt.AccessNamed("Down")
		if !ok {
			return
		}
		p := ui.Point{X: at.Bounds.X + at.Bounds.W/2, Y: at.Bounds.Y + at.Bounds.H/2}
		tt.FingerDown(p)
		for range 15 {
			p.X -= 14
			tt.FingerMove(p)
			tt.Advance(0)
		}
		tt.FingerUp(p)
		tt.Advance(time.Second)
	}
	wait := func(tt *ui.Tester) { tt.Advance(time.Second) }
	last := `{"Last":[{"Machine":"devbox","Folder":"/home/me/src/web","Harness":"claude-code"},{"Machine":"devbox","Folder":"/home/me/src/api","Harness":"codex","Copy":true},{"Machine":"laptop","Folder":"/home/me/src/tuios","Harness":"claude-code"}]}`
	return []shot{
		{name: "hold-home", act: loaded(wait, func(tt *ui.Tester) { tt.Scroll(ui.Point{X: 160, Y: 300}, 0, 420) }, wait, held("dark-mode"))},
		{name: "hold-project", prep: on(phone.TabProjects), act: loaded(wait, held("web"))},
		{name: "hold-new", kept: last, act: loaded(wait, held("New"))},
		{name: "hold-tab", prep: pane(), act: loaded(wait, held("shell"))},
		{name: "hold-tab-agent", prep: pane(), act: loaded(wait, held("auth-refresh"))},
		{name: "hold-space", prep: pane(many), act: loaded(wait, held("Workspace 1"))},
		{name: "ask-more", prep: question, act: loaded(wait, click("More for auth-refresh"))},
		{name: "ask-more-answers", prep: question, act: loaded(wait, click("More answers"))},
		{name: "pane-unsent-menu", prep: pane(late), act: loaded(wait, click("Some of your typing possibly did not reach the pane."))},
		{name: "pane-works", keys: phone.KeyBarAlways, prep: pane(works), act: loaded(wait)},
		{name: "pane-works-keys", keys: phone.KeyBarAlways, prep: pane(works), act: loaded(wait, turned)},
		{name: "pane-works-menu", prep: pane(works), act: loaded(wait, paneMenu)},
		{name: "pane-works-tray", keys: phone.KeyBarAlways, prep: pane(works), act: loaded(wait, click("Actions"))},
		{name: "pane-menu-lost", prep: pane(lost), act: loaded(wait, paneMenu)},
		{name: "pane-menu-look", prep: pane(looks), act: loaded(wait, paneMenu)},
		{name: "pane-menu-move", prep: pane(many), act: loaded(wait, paneMenu, click("Move the pane"))},
	}
}
