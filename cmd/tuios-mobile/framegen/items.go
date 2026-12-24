//go:build mygo0

package main

import (
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const failPrompt = "Split the users table in two and keep both in step until the old one is gone."

func (f *fixture) mailReply(params map[string]any) any {
	if params["thread"] != uint64(7) {
		return map[string]any{}
	}
	return map[string]any{"messages": []dc.Message{
		{From: "human", To: "w3", Text: "Tell me when you know why the upload test fails.", SentAt: ago(52 * time.Minute)},
		{From: "w3", To: "human", Unread: true, SentAt: ago(3 * time.Minute),
			Text: "The upload test fails because two workers take the same job.\n\nI can lock the row, or give each worker its own queue. The lock is a small change. The queues are faster, but they need a migration.\n\nWhich one do you want?"},
	}}
}

func itemShots() []shot {
	sheet := func(machine int, it dc.AttentionItem, ag *dc.Agent) func(*phone.App, *fixture) {
		return func(a *phone.App, f *fixture) {
			it.ID, it.Since = "i1", ago(3*time.Minute)
			m := &f.machines[machine]
			m.State.Items = append(m.State.Items, it)
			r := phone.Row{Machine: m.Name, Item: &it, Since: it.Since}
			for i := range m.State.Agents {
				if m.State.Agents[i].Window == it.Window {
					r.Agent = &m.State.Agents[i]
				}
			}
			if ag != nil {
				r.Agent = ag
			}
			if r.Agent != nil {
				r.State = r.Agent.State
			}
			if it.Kind == "" {
				r.Item = nil
			}
			a.OpenItem(r)
		}
	}
	item := func(kind, session, window, harness, name, summary string) dc.AttentionItem {
		return dc.AttentionItem{Kind: kind, Session: session, Window: window, Harness: harness, Name: name, Summary: summary}
	}
	mail := item(dc.AttentionMail, "api", "w3", "codex", "flaky-tests", "The upload test fails because two workers take the same job.")
	mail.Thread = 7
	resume := item(dc.AttentionResume, "api", "w6", "claude-code", "rate-limits", "claude --resume 4f2a9c1e --dangerously-skip-permissions")
	resume.RiskyFlags = []string{"--dangerously-skip-permissions"}
	access := item(dc.AttentionAsk, "web", "w1", "claude-code", "auth-refresh", "auth-refresh asks to answer the questions of its workers")
	access.RequestID, access.Options = "r9", []string{"Yes", "No"}
	access.Access = &dc.AccessAsk{Kind: "lead", Who: "claude in pane w1 of web", Reason: "Three workers wait at a question that I can answer from the plan.",
		Meaning: []string{"It can answer the questions of the agents that it started.", "It can do this until you take the access back."}, Warning: "An answer can allow a command to run."}
	failed := &dc.Agent{Window: "w7", Session: "infra", Name: "migrations", Harness: "claude-code", State: dc.AgentErrored, StateAt: ago(6 * time.Minute), Reason: "relation users_v2 already exists", Meta: map[string]any{"prompt": failPrompt}}
	kinds := []struct {
		name string
		prep func(*phone.App, *fixture)
	}{
		{"mail", sheet(0, mail, nil)},
		{"failed", sheet(2, dc.AttentionItem{}, failed)},
		{"notice", sheet(0, item(dc.AttentionErrored, "", "", "", "Low memory", "tuios starts no new agents until 2 GB of memory is free."), nil)},
		{"resume", sheet(0, resume, nil)},
		{"access", sheet(0, access, nil)},
		{"list", func(a *phone.App, f *fixture) {
			f.machines[0].State.Items = append(f.machines[0].State.Items, resume)
			f.machines[0].State.Items[2].ID = "i1"
			f.machines[0].State.Inbox = appui.BuildInbox(f.machines[0].State.Agents, f.machines[0].State.Items)
		}},
	}
	var out []shot
	for _, k := range kinds {
		out = append(out, shot{name: "item-" + k.name + "-phone", w: 393, h: 852, prep: k.prep}, shot{name: "item-" + k.name + "-tablet", w: 1280, h: 800, prep: k.prep})
	}
	out[len(out)-2].act = func(tt *ui.Tester) { tt.Wheel(196, 500, 0, 2000) }
	return out
}
