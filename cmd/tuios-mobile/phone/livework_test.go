package phone

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/livecard"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

func talkWith(older string, entries ...appui.Entry) *appui.Conversation {
	c := &appui.Conversation{}
	for i := range entries {
		entries[i].ID = itoa(i)
	}
	c.Take(appui.Page{Entries: entries, Older: older})
	return c
}

// TestWorkIsOnlyWhatTheConversationSays: a fact that the app did not read is
// not there. An edit that failed is no change, and a finished plan of an
// earlier turn is no plan.
func TestWorkIsOnlyWhatTheConversationSays(t *testing.T) {
	user := appui.Entry{Role: transcriptview.RoleUser, Kind: transcriptview.KindText, Text: "Split it", At: 7000}
	says := func(s string) appui.Entry {
		return appui.Entry{Role: transcriptview.RoleAssistant, Kind: transcriptview.KindText, Text: s}
	}
	todos := func(status ...string) appui.Entry {
		e := appui.Entry{Role: transcriptview.RoleAssistant, Kind: transcriptview.KindTodos}
		for i, st := range status {
			e.Todos = append(e.Todos, transcriptview.Todo{Text: "step " + itoa(i+1), Status: st})
		}
		return e
	}
	edit := func(id, file, status string) []appui.Entry {
		return []appui.Entry{{Role: transcriptview.RoleAssistant, Kind: transcriptview.KindToolCall, Tool: "Edit", ToolID: id, Diff: &transcriptview.Diff{File: file, Added: 3, Removed: 1}},
			{Role: transcriptview.RoleTool, Kind: transcriptview.KindToolResult, ToolID: id, Status: status}}
	}
	all := []appui.Entry{user, says("I look at it."), todos("completed", "in_progress", "pending")}
	all = append(all, edit("a", "x.go", "ok")...)
	all = append(all, edit("b", "y.go", "error")...)
	w := WorkOf(talkWith("", append(all, says("**Rounding** happens in [split.go](x/split.go) twice. I move it."))...), false)
	if w.Start != 7000 || w.Say != "Rounding happens in split.go twice." || w.Plan == nil || *w.Plan != (livecard.Plan{Done: 1, At: 2, Total: 3, Now: "step 2"}) || w.Changes == nil || *w.Changes != (livecard.Changes{Files: 1, Added: 3, Removed: 1}) {
		t.Errorf("a turn: %+v, plan %+v, changes %+v", w, w.Plan, w.Changes)
	}
	if w = WorkOf(talkWith("older", all[1:]...), false); !w.Cut || w.Changes != nil || w.Start != 0 {
		t.Errorf("a turn that began before what the app read: %+v", w)
	}
	if w = WorkOf(talkWith("", user, todos("completed"), user), false); w.Plan != nil || w.Changes != nil || w.Say != "" || !w.Known {
		t.Errorf("a new turn: %+v", w)
	}
	if w = WorkOf(talkWith(""), false); !w.Known || w.Plan != nil {
		t.Errorf("an empty conversation: %+v", w)
	}
	for md, want := range map[string]string{
		"Done.\n\nSplit invoices now round one time only. More.": "Done.",
		"Done. Split invoices now round one time only. More.":    "Done. Split invoices now round one time only.",
		"## Result\n\nAll good":                                  "Result",
		"```go\nx := 1\n```\nThe code above is the fix.":         "The code above is the fix.",
		"- first point of it\n- second":                          "first point of it second",
	} {
		if got := spoken(md); got != want {
			t.Errorf("%q says %q, want %q", md, got, want)
		}
	}
}

// TestTheCardInEachLook: the texts and the facts of the card for one and
// several agents in each look.
func TestTheCardInEachLook(t *testing.T) {
	at := func(m int) int64 { return time.Date(2026, 1, 2, 10, m, 0, 0, time.UTC).UnixNano() }
	agent := func(name, state, now string, m int) dc.Agent {
		return dc.Agent{Session: "web", Window: name, Name: name, State: state, StateAt: at(m), Meta: map[string]any{appui.MetaNow: now}}
	}
	facts := CardFacts{Work: func(k AgentKey) Work {
		if k.Window != "billing" {
			return Work{Known: true}
		}
		return Work{Known: true, Start: at(1) / 1e6, Say: "Rounding happens twice.", Plan: &livecard.Plan{Done: 4, At: 5, Total: 7}, Changes: &livecard.Changes{Files: 2, Added: 128, Removed: 34}}
	}, Ask: func(r Row) *livecard.Ask {
		if r.State != dc.AgentNeedsInput {
			return nil
		}
		return &livecard.Ask{ID: "q", Command: "git push", May: []string{livecard.Allow, livecard.Deny}}
	}}
	of := func(look livecard.Look, up bool, agents ...dc.Agent) livecard.Card {
		var keys []AgentKey
		for _, a := range agents {
			keys = append(keys, AgentKey{"devbox", "web", a.Window})
		}
		return LiveCardOf([]Machine{{Name: "devbox", State: appui.State{Up: up, Agents: agents}}}, keys, 5, time.UTC, facts).Card(look, LockRule{Show: LockFull}, false)
	}
	billing, docs, login := agent("billing", dc.AgentWorking, "Edit: a/split.go", 2), agent("docs", dc.AgentWorking, "Bash: make links", 3), agent("login", dc.AgentWorking, "Read: b/session.go", 4)
	asks, done := agent("docs", dc.AgentNeedsInput, "", 5), agent("billing", dc.AgentIdle, "", 9)
	old := agent("login", dc.AgentNeedsInput, "", 1)
	for name, tc := range map[string]struct {
		c                        livecard.Card
		title, side, chip, first string
		more                     int
	}{
		"task, one":           {of(livecard.Task, true, billing), "billing is at work", "", "5/7", "billing", 0},
		"task, no plan":       {of(livecard.Task, true, docs), "docs is at work", "", "At work", "docs", 0},
		"task, three":         {of(livecard.Task, true, billing, asks, login), "docs needs you", "2 more at work", "Asks", "docs", 0},
		"tilly, one":          {of(livecard.Tilly, true, billing), "billing is at work", "", "split.go", "billing", 0},
		"list, three":         {of(livecard.List, true, billing, docs, login), "3 agents at work", "devbox", "3", "billing", 0},
		"list, one asks":      {of(livecard.List, true, billing, asks, login), "1 needs you", "2 at work", "1 asks", "docs", 0},
		"list, the oldest":    {of(livecard.List, true, billing, asks, old), "2 need you", "1 at work", "2 ask", "login", 0},
		"list, one done":      {of(livecard.List, true, done, docs, login), "1 done, 2 at work", "devbox", "2", "docs", 0},
		"list, one agent":     {of(livecard.List, true, billing), "billing is at work", "", "At work", "billing", 0},
		"list, seven":         {of(livecard.List, true, billing, docs, login, agent("d", dc.AgentWorking, "", 5), agent("e", dc.AgentWorking, "", 6), agent("f", dc.AgentWorking, "", 7), agent("g", dc.AgentWorking, "", 8)), "7 agents at work", "devbox", "7", "billing", 4},
		"list, not connected": {of(livecard.List, false, billing, docs), "2 agents without news", "devbox", "Offline", "billing", 0},
	} {
		if tc.c.Title != tc.title || tc.c.Side != tc.side || tc.c.Chip != tc.chip || tc.c.Agents[0].Name != tc.first || tc.c.More != tc.more {
			t.Errorf("%s: %q, %q, %q, %s, %d more", name, tc.c.Title, tc.c.Side, tc.c.Chip, tc.c.Agents[0].Name, tc.c.More)
		}
	}
	whole := of(livecard.Task, true, billing)
	a := whole.Agents[0]
	if a.Step == nil || *a.Step != (livecard.Step{Kind: livecard.Edit, Word: "Edit", Text: "split.go"}) || a.Where != "web on devbox" || a.Since != at(1)/1e6 || whole.Since != a.Since || a.Took != 0 {
		t.Errorf("at work: %+v", a)
	}
	if a = of(livecard.Task, true, done).Agents[0]; a.State != livecard.Ended || a.Step != nil || a.Took != (8*time.Minute).Milliseconds() {
		t.Errorf("done: %+v", a)
	}
	if a = of(livecard.Task, false, billing).Agents[0]; a.State != livecard.Lost || a.Since != 0 || a.Step != nil {
		t.Errorf("not connected: %+v", a)
	}
	if a = of(livecard.Task, false, asks).Agents[0]; a.State != livecard.Needs || len(a.Ask.May) != 0 {
		t.Errorf("a question of a machine that is gone: %+v", a.Ask)
	}
}
