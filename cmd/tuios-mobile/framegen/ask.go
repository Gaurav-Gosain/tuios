package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func askShots() []shot {
	open := func(it dc.AttentionItem, more func(b *phonetest.Backend)) func(*phone.App, *phonetest.Backend) {
		return func(a *phone.App, b *phonetest.Backend) {
			it.Session, it.Window, it.Harness, it.Name = "web", "w1", "claude-code", "auth-refresh"
			it.ID, it.Since = "a1", phonetest.Ago(0)
			a.Hooks.Dictate = func() (string, error) { return "", nil }
			ask(b, it)
			if more != nil {
				more(b)
			}
			a.OpenAlert(phone.Row{Machine: "devbox", Item: &it})
		}
	}
	held := func(summary string) dc.AttentionItem {
		return dc.AttentionItem{Kind: dc.AttentionApproval, Summary: summary, RequestID: "r1", Options: []string{"once", "always", "deny"}}
	}
	with := func(it dc.AttentionItem, fn func(*dc.AttentionItem)) dc.AttentionItem {
		fn(&it)
		return it
	}
	var steps []string
	for i := range 40 {
		steps = append(steps, fmt.Sprintf("echo step %02d", i+1))
	}
	question := dc.AttentionItem{Kind: dc.AttentionQuestion, Summary: "Which database do the tests use?"}
	prompt := func(b *phonetest.Backend) {
		b.Prompts = map[string]dc.Prompt{"w1": {Found: true, PromptID: "p1", Message: "Which database do the tests use?", Actions: []string{"choose", "text"},
			Options: []dc.PromptOption{{N: 1, Label: "A new SQLite file for each test"}, {N: 2, Label: "One Postgres server, with a schema for each test"}}}}
	}
	always := func(a *phone.App, b *phonetest.Backend) {
		ask(b, dc.AttentionItem{ID: "a1", Kind: dc.AttentionApproval, Session: "web", Window: "w1", Harness: "claude-code", Name: "auth-refresh", Summary: "approve Bash: go test ./internal/auth/... -run Refresh -count=1", RequestID: "r1", Options: []string{"once", "always", "deny"}, AlwaysScope: []string{"Bash(go test:*) in .claude/settings.local.json"}, Since: phonetest.Ago(0)})
		a.Redraw()
		a.Open(phone.Route{Machine: "devbox", Session: "web", Window: "w1", Title: "auth-refresh"}, false)
	}
	return []shot{
		{name: "ask-small", prep: always},
		{name: "ask-small-all", prep: always, act: func(tt *ui.Tester) {
			tt.Advance(time.Second)
			if _, ok := tt.Find("More answers"); ok {
				click("More answers")(tt)
			}
		}},
		{name: "ask-command", prep: open(with(held("approve Bash: go test ./internal/auth/... -run Refresh -count=1"), func(it *dc.AttentionItem) {
			it.AlwaysScope = []string{"Bash(go test:*) in .claude/settings.local.json"}
		}), nil)},
		{name: "ask-long", prep: open(held("approve Bash: echo step 01…"), func(b *phonetest.Backend) {
			b.Approvals = map[string]dc.Approval{"r1": {Target: strings.Join(steps, "\n")}}
		})},
		{name: "ask-risky", prep: open(with(held("approve Bash: rm -rf build dist"), func(it *dc.AttentionItem) { it.Risk = []string{"recursive delete"} }), nil), act: func(tt *ui.Tester) {
			tt.Advance(time.Second)
			click("Allow once")(tt)
		}},
		{name: "ask-edit", prep: open(with(held("approve Edit: internal/auth/token.go"), func(it *dc.AttentionItem) { it.HeldEdit = true }), func(b *phonetest.Backend) {
			b.Approvals = map[string]dc.Approval{"r1": {EditSHA: "e1", Edit: &dc.HeldEdit{Tool: "Edit", Path: "internal/auth/token.go", Hunks: []dc.EditHunk{
				{Old: "func (t Token) Stale() bool {\n\treturn time.Now().After(t.ExpiresAt)\n}", New: "func (t Token) Stale() bool {\n\treturn time.Now().Add(refreshSkew).After(t.ExpiresAt)\n}"}}}}}
		})},
		{name: "ask-plan", prep: open(with(held("Refresh tokens before they end"), func(it *dc.AttentionItem) { it.Kind, it.PlanSHA = dc.AttentionPlan, "p" }), func(b *phonetest.Backend) {
			b.Approvals = map[string]dc.Approval{"r1": {PlanSHA: "p", Plan: "## Refresh tokens before they end\n\n1. Add `refreshSkew` of 30 seconds to **token.go**.\n2. Refresh when less than that is left.\n3. Test a token that ends in 29 seconds.\n\n```go\nconst refreshSkew = 30 * time.Second\n```\n"}}
		})},
		{name: "ask-choices", prep: open(dc.AttentionItem{Kind: dc.AttentionAsk, Summary: "The tests pass. What do I do with the branch?", RequestID: "r1", Options: []string{"Open a pull request", "Push it, no pull request", "Leave it"}}, nil)},
		{name: "ask-over", prep: open(question, prompt)},
		{name: "ask-over-line", prep: open(question, prompt), act: func(tt *ui.Tester) {
			tt.Advance(time.Second)
			click("Later: auth-refresh")(tt)
		}},
		{name: "ask-pane", prep: func(a *phone.App, b *phonetest.Backend) {
			ask(b, dc.AttentionItem{ID: "a1", Kind: dc.AttentionApproval, Session: "web", Window: "w1", Harness: "claude-code", Name: "auth-refresh", Summary: "approve Bash: go test ./internal/auth/... -run Refresh -count=1", RequestID: "r1", Options: []string{"once", "deny"}, Since: phonetest.Ago(0)})
			a.Redraw()
			a.Open(phone.Route{Machine: "devbox", Session: "web", Window: "w1", Title: "auth-refresh"}, false)
		}},
		{name: "ask-pane-line", prep: func(a *phone.App, b *phonetest.Backend) {
			ask(b, dc.AttentionItem{ID: "a1", Kind: dc.AttentionApproval, Session: "web", Window: "w1", Harness: "claude-code", Name: "auth-refresh", Summary: "approve Bash: go test ./internal/auth/... -run Refresh -count=1", RequestID: "r1", Options: []string{"once", "deny"}, Since: phonetest.Ago(0)})
			a.Redraw()
			a.Open(phone.Route{Machine: "devbox", Session: "web", Window: "w20", Title: "web"}, false)
		}},
		{name: "ask-mail", prep: open(dc.AttentionItem{Kind: dc.AttentionMail, Summary: "The build is green on both machines."}, nil)},
		{name: "ask-access", prep: open(dc.AttentionItem{Kind: dc.AttentionAsk, Summary: "auth-refresh asks to answer its workers", RequestID: "r1", Options: []string{"Yes", "No"},
			Access: &dc.AccessAsk{Who: "claude in pane w1", Reason: "Three workers wait.", Meaning: []string{"It can answer their questions."}, Warning: "It can allow commands."}}, nil)},
		{name: "ask-resume", prep: open(dc.AttentionItem{Kind: dc.AttentionResume, Summary: "claude --resume 4f2a", RiskyFlags: []string{"--dangerously-skip-permissions"}}, nil)},
		{name: "ask-snooze", prep: open(dc.AttentionItem{Kind: dc.AttentionErrored, Summary: "The API refused the key."}, nil), act: click("Snooze")},
		{name: "ask-error", prep: open(dc.AttentionItem{Kind: dc.AttentionErrored, Summary: "The API refused the key."}, nil)},
		{name: "ask-denied", prep: open(held("approve Bash: go vet ./..."), func(b *phonetest.Backend) {
			b.Machines[0].Rights = phone.Rights{May: map[string]bool{"list": true, "respond": false}, Table: "[hosts.phone]"}
		})},
		{name: "ask-away", prep: open(held("approve Bash: go vet ./..."), nil), act: func(tt *ui.Tester) {
			tt.Advance(time.Second)
			away()
		}},
		{name: "home-many", prep: func(_ *phone.App, b *phonetest.Backend) { askMany(b) }},
		{name: "home-long", prep: func(_ *phone.App, b *phonetest.Backend) { long(b) }},
	}
}

var away = func() {}

func ask(b *phonetest.Backend, it dc.AttentionItem) {
	st := &b.Machines[0].State
	st.Items = append([]dc.AttentionItem{it}, st.Items[1:]...)
	st.Inbox = appui.BuildInbox(st.Agents, st.Items)
}

func askMany(b *phonetest.Backend) {
	st := &b.Machines[0].State
	st.Items = append(st.Items,
		dc.AttentionItem{ID: "a3", Kind: dc.AttentionApproval, Session: "web", Window: "w5", Harness: "codex", Name: "dark-mode", Summary: "approve Bash: rm -rf node_modules", Risk: []string{"recursive delete"}, RequestID: "r3", Options: []string{"once", "deny"}, Since: phonetest.Ago(3 * time.Minute)},
		dc.AttentionItem{ID: "a4", Kind: dc.AttentionPlan, Session: "api", Window: "w6", Harness: "claude-code", Name: "rate-limits", Summary: "Count retries once", RequestID: "r4", PlanSHA: "p", Since: phonetest.Ago(4 * time.Minute)},
		dc.AttentionItem{ID: "a5", Kind: dc.AttentionMail, Session: "web", Window: "w5", Harness: "codex", Name: "dark-mode", Summary: "The build is green.", Since: phonetest.Ago(5 * time.Minute)})
	st.Inbox = appui.BuildInbox(st.Agents, st.Items)
}
