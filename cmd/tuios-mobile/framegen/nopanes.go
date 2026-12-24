package main

import (
	"slices"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func bare(prep func(a *phone.App, f *fixture)) func(a *phone.App, f *fixture) {
	return func(a *phone.App, f *fixture) {
		f.bare = true
		st := &f.machines[0].State
		st.Items = nil
		st.Agents = slices.DeleteFunc(st.Agents, func(ag dc.Agent) bool { return ag.Session == "web" })
		st.Inbox = appui.BuildInbox(st.Agents, st.Items)
		prep(a, f)
	}
}

func onlyLooks(prep func(a *phone.App, f *fixture)) func(a *phone.App, f *fixture) {
	return func(a *phone.App, f *fixture) {
		f.looks = true
		prep(a, f)
	}
}

func (f *fixture) starts(verb string) (map[string]any, error) {
	if verb == "session-info" {
		return map[string]any{"start_dir": "/home/me/src/web"}, nil
	}
	if f.looks && verb != "list-conversations" {
		need := "open"
		if verb == "swap-window" {
			need = "write"
		}
		return nil, &dc.VerbCallError{Code: "forbidden", Message: verb + " is refused", Hint: &dc.VerbHint{Missing: []string{need}, Table: "[hosts.tablet]"}}
	}
	if verb == "list-conversations" {
		return map[string]any{"conversations": []map[string]any{
			{"harness": "claude-code", "cwd": "/home/me/src/web", "ended_at": 5},
			{"harness": "claude-code", "cwd": "/home/me/src/api", "ended_at": 5},
			{"harness": "claude-code", "cwd": "/home/me/work/billing", "ended_at": 4},
			{"harness": "codex", "cwd": "/home/me/notes", "ended_at": 3},
		}}, nil
	}
	return map[string]any{"agents": []map[string]any{
		{"harness": "aider", "name": "Aider", "command": "aider", "installed": false},
		{"harness": "claude-code", "name": "Claude Code", "command": "claude", "installed": true, "signed_in": "yes"},
		{"harness": "codex", "name": "Codex", "command": "codex", "installed": true, "signed_in": "yes"},
		{"harness": "gemini", "name": "Gemini CLI", "command": "gemini", "installed": true, "signed_in": "no"},
		{"harness": "opencode", "name": "OpenCode", "command": "opencode", "installed": true},
	}}, nil
}
