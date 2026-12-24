//go:build mygo0

package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func (f *fixture) Decide(string, dc.AttentionItem, dc.ApprovalReply) error { return f.answer }
func (f *fixture) AnswerAsk(string, dc.AttentionItem, string) error        { return f.answer }
func (f *fixture) Approval(string, string) (dc.Approval, error)            { return f.approval, nil }
func (f *fixture) Prompt(string, string, string) (dc.Prompt, error)        { return f.prompt, nil }
func (f *fixture) Answer(string, string, string, dc.PromptAnswer) (dc.PromptResult, error) {
	return dc.PromptResult{SettledBy: "state"}, f.answer
}
func (f *fixture) Mail(string, string, string, string) error             { return nil }
func (f *fixture) Queue(string, dc.QueuedPrompt) (string, error)         { return "", nil }
func (f *fixture) Queued(string, string, string) ([]phone.Queued, error) { return f.queued, nil }
func (f *fixture) Unqueue(string, string, string, string) error          { return nil }
func (f *fixture) SendNow(string, string, string, string) error          { return nil }

func (f *fixture) item(i int, fn func(it *dc.AttentionItem)) {
	st := &f.machines[0].State
	fn(&st.Items[i])
	st.Inbox = appui.BuildInbox(st.Agents, st.Items)
}

const migrate = `set -euo pipefail
export DATABASE_URL="$STAGING_DATABASE_URL"
psql "$DATABASE_URL" -c 'select count(*) from users_v2'
`

func longCommand() string {
	var b strings.Builder
	b.WriteString(migrate)
	for i := range 35 {
		fmt.Fprintf(&b, "./scripts/migrate.sh --table users_v2 --part %02d --of 35\n", i+1)
	}
	return b.String() + "psql \"$DATABASE_URL\" -c 'vacuum analyze users_v2'\necho migration done"
}

const plan = "## Refresh tokens before they expire\n\n" +
	"1. Add `ExpiresWithin` to `internal/auth/token.go`.\n" +
	"2. Call it from `Stale` with a skew of 30 seconds.\n" +
	"3. Add a test for a token that is exactly 29 seconds old.\n" +
	"4. Run the auth tests with the race detector.\n\n" +
	"The public API does not change. No migration is necessary."

var sizes = []struct {
	name string
	w, h int
	zoom float32
}{{"phone", 390, 844, 0}, {"phone-large", 390, 844, 1.4}, {"phone-wide", 844, 390, 0}, {"tablet", 1280, 800, 0}, {"tablet-tall", 800, 1280, 0}}

func safeShots(click func(tt *ui.Tester, name string)) []shot {
	sheet := func(a *phone.App, f *fixture, i int) {
		it := f.machines[0].State.Items[i]
		ag := f.machines[0].State.Agents[i]
		a.OpenItem(phone.Row{Machine: "devbox", Agent: &ag, Item: &it, Since: it.Since, State: ag.State})
	}
	long := func(a *phone.App, f *fixture) {
		f.item(0, func(it *dc.AttentionItem) {
			it.Summary = "approve Bash: " + strings.SplitN(longCommand(), "\n", 2)[0] + "…"
			it.AlwaysScope = []string{"Bash(./scripts/migrate.sh:*) in .claude/settings.local.json"}
		})
		f.approval = dc.Approval{Target: longCommand()}
		sheet(a, f, 0)
	}
	risk := func(a *phone.App, f *fixture) {
		f.item(0, func(it *dc.AttentionItem) {
			it.Summary, it.Risk = "approve Bash: rm -rf build/ && make release", []string{"rm-recursive"}
		})
		f.approval = dc.Approval{Risk: []dc.RiskReason{{Rule: "rm-recursive", Why: "The command deletes a folder and all files in it."}}}
		sheet(a, f, 0)
	}
	held := func(f *fixture) {
		f.item(0, func(it *dc.AttentionItem) {
			it.Kind, it.Summary, it.PlanSHA, it.Options = dc.AttentionPlan, "plan: Refresh tokens before they expire", "p1", []string{"once", "always", "deny"}
		})
		f.approval = dc.Approval{Plan: plan, PlanSHA: "p1"}
	}
	edit := func(a *phone.App, f *fixture) {
		f.item(0, func(it *dc.AttentionItem) { it.Summary, it.HeldEdit = "approve Edit: internal/auth/token.go", true })
		f.approval = dc.Approval{EditSHA: "e1", Edit: &dc.HeldEdit{Tool: "Edit", Path: "internal/auth/token.go", Hunks: []dc.EditHunk{
			{Old: "\treturn time.Now().Before(t.ExpiresAt)", New: "\treturn t.ExpiresWithin(refreshSkew)"},
			{Old: "// refreshSkew is unused.\nconst refreshSkew = 0", New: "// refreshSkew is how early a token refreshes.\nconst refreshSkew = 30 * time.Second"}}}}
		sheet(a, f, 0)
	}
	question := func(p dc.Prompt) func(a *phone.App, f *fixture) {
		return func(a *phone.App, f *fixture) {
			p.Found, p.PromptID = true, "p1"
			f.prompt = p
			a.OpenAgent("devbox", "api", "w3")
		}
	}
	options := dc.Prompt{Actions: []string{"choose", "text"}, Options: []dc.PromptOption{{N: 1, Label: "Quarantine the test now"}, {N: 2, Label: "Fix the race in upload/queue.go"}, {N: 3, Label: "Do both, in two commits"}}}
	agy := func(a *phone.App, f *fixture) {
		f.item(1, func(it *dc.AttentionItem) {
			it.Kind, it.Harness, it.Summary = dc.AttentionApproval, "antigravity", "approve Command: go test -race ./upload"
		})
		f.machines[0].State.Agents[1].Harness = "antigravity"
		question(dc.Prompt{Harness: "antigravity", Actions: []string{"approve", "approve_always", "deny"},
			Detail: []string{"go test -race -count=200 -run TestUploadRetry ./upload", "", "Directory: ~/src/api"}})(a, f)
	}
	unsent := func(state, why string) map[string]string {
		return map[string]string{"unsent": fmt.Sprintf(`[
{"id":"1","machine":"devbox","session":"web","window":"w5","title":"dark-mode","harness":"codex","text":"Also follow the system setting when the person has made no choice.","at":%d,"state":%q,"why":%q},
{"id":"2","machine":"devbox","session":"web","window":"w5","title":"dark-mode","harness":"codex","text":"Then open a pull request.","at":%d,"state":"waits"}]`,
			now.Add(-3*time.Minute).UnixNano(), state, why, now.Add(-time.Minute).UnixNano())}
	}
	on := func(a *phone.App, f *fixture) { a.OpenAgent("devbox", "web", "w5") }
	off := func(a *phone.App, f *fixture) {
		f.machines[0] = offline(f.machines[0])
		on(a, f)
	}
	pane := func(a *phone.App, f *fixture) {
		f.unsent = [2]int{0, 24}
		f.machines[0].State.Items = nil
		a.Open(phone.Route{Kind: 0, Machine: "devbox", Session: "web", Window: "w1", Title: "auth-refresh", Harness: "claude-code"}, false)
	}
	var out []shot
	each := func(name string, prep func(a *phone.App, f *fixture), kept map[string]string, act func(tt *ui.Tester)) {
		for _, size := range sizes {
			out = append(out, shot{name: "safe-" + name + "-" + size.name, w: size.w, h: size.h, zoom: size.zoom, prep: prep, kept: kept, act: act})
		}
	}
	each("sheet-long", long, nil, nil)
	each("sheet-long-end", long, nil, func(tt *ui.Tester) {
		if n, ok := tt.Access("Allow once"); ok {
			tt.Scroll(n.Bounds.X+20, n.Bounds.Y-60, 0, 9000)
		}
	})
	each("sheet-risk", risk, nil, func(tt *ui.Tester) { click(tt, "Allow once") })
	each("sheet-plan", func(a *phone.App, f *fixture) {
		held(f)
		sheet(a, f, 0)
	}, nil, nil)
	each("sheet-edit", edit, nil, nil)
	each("talk-plan", func(a *phone.App, f *fixture) {
		held(f)
		a.OpenAgent("devbox", "web", "w1")
	}, nil, nil)
	each("talk-options", question(options), nil, nil)
	each("talk-open-pane", question(dc.Prompt{}), nil, nil)
	each("talk-antigravity", agy, nil, nil)
	each("talk-offline", off, unsent("waits", ""), nil)
	each("talk-refused", on, unsent("refused", "Too many messages wait for this agent."), nil)
	each("talk-asks", on, unsent("asks", ""), nil)
	each("inbox-unsent", func(a *phone.App, f *fixture) { f.machines[1] = offline(f.machines[1]) }, unsent("asks", ""), nil)
	each("inbox-offline", func(a *phone.App, f *fixture) { f.machines[0] = offline(f.machines[0]) }, unsent("waits", ""), nil)
	each("pane-unsent", pane, nil, nil)
	return out
}
