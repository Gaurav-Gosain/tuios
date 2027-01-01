package main

import (
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func reviewShots() []shot {
	agent := func(change func(b *phonetest.Backend, r *phonetest.Repo)) func(a *phone.App, b *phonetest.Backend) {
		return func(a *phone.App, b *phonetest.Backend) {
			repo := b.AddChanges(phonetest.Changes()...)
			if change != nil {
				change(b, repo)
			}
			for _, e := range b.Machines[0].State.Agents {
				if e.Window == "w6" {
					a.OpenAlert(phone.Row{Machine: "devbox", Agent: &e, State: e.State, Since: e.StateAt})
				}
			}
		}
	}
	steps := func(names ...string) func(*ui.Tester) {
		return func(tt *ui.Tester) {
			for _, name := range append([]string{"Conversation menu"}, names...) {
				settle(tt)
				if strings.HasPrefix(name, "Jump to file.") {
					if _, ok := tt.AccessNamed(name); !ok {
						continue
					}
				}
				click(name)(tt)
			}
			settle(tt)
		}
	}
	line := func(tt *ui.Tester) {
		for _, i := range tt.AccessAll() {
			if strings.HasPrefix(i.Name, "Added line 40") {
				click(i.Name)(tt)
				settle(tt)
				click("Write note")(tt)
				break
			}
		}
		settle(tt)
	}
	note := func(tt *ui.Tester) {
		steps("Changes")(tt)
		line(tt)
		tt.Type("Say why it is 30 seconds. Take the number from the config if there is one.")
		settle(tt)
	}
	saved := func(tt *ui.Tester) {
		note(tt)
		click("Save note")(tt)
		settle(tt)
	}
	shots := []shot{
		{name: "changes", prep: agent(nil), act: steps("Changes")},
		{name: "changes-files", prep: agent(nil), act: steps("Changes", "Jump to file. This is internal/auth/token.go")},
		{name: "changes-write", prep: agent(nil), act: func(tt *ui.Tester) { note(tt); keyboard() }},
		{name: "changes-saved", prep: agent(nil), act: saved},
		{name: "changes-delete", prep: agent(nil), act: func(tt *ui.Tester) { saved(tt); click("Delete")(tt) }},
		{name: "changes-hold", prep: agent(nil), act: func(tt *ui.Tester) {
			steps("Changes")(tt)
			for _, i := range tt.AccessAll() {
				if strings.HasPrefix(i.Name, "Added line 40") {
					tt.FingerDown(ui.Point{X: i.Bounds.X + 90, Y: i.Bounds.Y + 6})
					tt.Advance(900 * time.Millisecond)
					return
				}
			}
		}},
		{name: "changes-large", prep: agent(func(_ *phonetest.Backend, r *phonetest.Repo) { r.Set(phonetest.Changes()[9]) }), act: steps("Changes")},
		{name: "changes-none", prep: agent(func(_ *phonetest.Backend, r *phonetest.Repo) { r.Set() }), act: steps("Changes")},
		{name: "changes-norepo", prep: agent(func(_ *phonetest.Backend, r *phonetest.Repo) {
			r.Fail(&dc.VerbCallError{Code: "not_repo", Message: "no repository"})
		}), act: steps("Changes")},
		{name: "changes-locked", prep: agent(func(b *phonetest.Backend, _ *phonetest.Repo) {
			b.Machines[0].Rights = phone.Rights{May: map[string]bool{"write": false}, Table: "[hosts.my-phone]"}
		}), act: steps("Changes")},
		{name: "changes-away", prep: agent(nil), act: func(tt *ui.Tester) { saved(tt); away() }},
		{name: "changes-checkpoint", prep: agent(nil), act: steps("Checkpoints", "Refresh tokens inside the skew, Checkpoint 2, 12m")},
		{name: "changes-step", prep: agent(nil), act: steps("Changes", "Jump to file. This is internal/auth/token.go", "internal/auth/client/refresh.go")},
	}
	for i := range shots {
		shots[i].hooks = func(h *phone.Hooks) { h.Keep = func(string, []byte) error { return nil } }
	}
	return shots
}
