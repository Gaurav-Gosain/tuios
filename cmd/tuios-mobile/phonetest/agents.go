package phonetest

import (
	"time"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type fields = map[string]any

// AnswerStarts has each machine offer agents and take new ones: Claude Code
// with a quota, Codex with little left, Antigravity with no known quota and
// Gemini, which is not signed in.
func (b *Backend) AnswerStarts() {
	at := func(d time.Duration) string { return Now.Add(d).Format(time.RFC3339) }
	b.On = map[string]func(string, map[string]any) (any, error){
		"agent-readiness": func(string, map[string]any) (any, error) {
			return fields{"agents": []fields{
				{"harness": "antigravity", "name": "Antigravity", "command": "agy", "installed": true, "signed_in": "unknown"},
				{"harness": "claude-code", "name": "Claude Code", "command": "claude", "installed": true, "signed_in": "yes"},
				{"harness": "codex", "name": "Codex", "command": "codex", "installed": true, "signed_in": "yes"},
				{"harness": "gemini", "name": "Gemini", "command": "gemini", "installed": true, "signed_in": "no"},
				{"harness": "amp", "name": "Amp", "command": "amp", "installed": false},
			}}, nil
		},
		"list-conversations": func(m string, _ map[string]any) (any, error) {
			if m != "devbox" {
				return fields{}, nil
			}
			return fields{"conversations": []fields{
				{"harness": "claude-code", "cwd": "/home/me/src/web", "ended_at": Ago(time.Hour)},
				{"harness": "claude-code", "cwd": "/home/me/src/api", "ended_at": Ago(3 * time.Hour)},
				{"harness": "codex", "cwd": "/home/me/src/billing-service-with-a-long-name/internal/invoices", "ended_at": Ago(50 * time.Hour)},
			}}, nil
		},
		"pane-usage": func(string, map[string]any) (any, error) {
			return fields{"quota": []fields{
				{"harness": "claude-code", "short": fields{"used_percent": 38, "resets_at": at(8*time.Hour + 19*time.Minute), "window_minutes": 300}, "week": fields{"used_percent": 21, "window_minutes": 10080}},
				{"harness": "codex", "week": fields{"used_percent": 91, "resets_at": at(5 * 24 * time.Hour), "window_minutes": 10080}},
			}}, nil
		},
		"start-agent": func(m string, p map[string]any) (any, error) {
			name, _ := p["name"].(string)
			b.addAgent(m, p["session"].(string), "w20", name)
			return fields{"session": p["session"], "window_id": "w20", "name": name}, nil
		},
		"new-worktree": func(m string, p map[string]any) (any, error) {
			name := p["branch"].(string)
			b.addAgent(m, name, "w20", "")
			return fields{"session": name, "window_id": "w20", "branch": name, "path": "/home/me/copies/" + name}, nil
		},
		"list-worktrees": func(string, map[string]any) (any, error) {
			return fields{"worktrees": []fields{{"changes": 0, "commits": 0}}}, nil
		},
		"file-list": func(_ string, p map[string]any) (any, error) {
			if dir, _ := p["dir"].(string); dir != "" && dir != "/home/me" {
				return fields{"dir": dir, "home": "/home/me", "parent": "/home/me", "entries": []fields{
					{"name": "api", "kind": "dir"}, {"name": "infra", "kind": "dir"}, {"name": "web", "kind": "dir"}, {"name": "notes.md", "kind": "file"},
				}}, nil
			}
			return fields{"dir": "/home/me", "home": "/home/me", "parent": "/home", "entries": []fields{
				{"name": "Documents", "kind": "dir"}, {"name": "Downloads", "kind": "dir"}, {"name": "src", "kind": "dir"}, {"name": "todo.txt", "kind": "file"},
			}}, nil
		},
	}
}

func (b *Backend) addAgent(m, session, window, name string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := range b.Machines {
		if b.Machines[i].Name == m {
			st := &b.Machines[i].State
			st.Agents = append(append([]dc.Agent(nil), st.Agents...), dc.Agent{Session: session, Window: window, Name: name, Harness: "claude-code", State: dc.AgentWorking, StateAt: Now.UnixNano()})
		}
	}
}
