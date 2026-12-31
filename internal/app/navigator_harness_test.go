package app

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

// TestNavigatorNamesAgentByHarness: an agent started under a sandbox wrapper
// has the wrapper as its foreground command, so the navigator read "nono"
// where the rail reads "claude". An agent pane is named by its harness; a
// plain pane keeps its foreground command.
func TestNavigatorNamesAgentByHarness(t *testing.T) {
	m, _ := sectionsTestOS(t, 120, 30)
	m.Windows = []*terminal.Window{
		{ID: "aaaaaaaa1111", CustomName: "fix", Workspace: 1, ForegroundCmd: "nono", AgentHarness: "claude-code", AgentState: "working"},
		{ID: "bbbbbbbb2222", CustomName: "edit", Workspace: 1, ForegroundCmd: "vim"},
	}
	s := m.navigatorCurrentSession()
	if len(s.Panes) != 2 {
		t.Fatalf("got %d panes, want 2", len(s.Panes))
	}
	if got := navPaneCommand(&s, &s.Panes[0]); got != "claude" {
		t.Errorf("agent pane command = %q, want claude", got)
	}
	if got := navPaneCommand(&s, &s.Panes[1]); got != "vim" {
		t.Errorf("plain pane command = %q, want vim", got)
	}
}

// TestNavLoadSessionReadsHarness: a session loaded over list-windows (another
// local session, or one on a host) carries each pane's harness.
func TestNavLoadSessionReadsHarness(t *testing.T) {
	client, server := net.Pipe()
	t.Cleanup(func() { _ = client.Close(); _ = server.Close() })
	go func() {
		r := bufio.NewReader(server)
		for {
			line, err := r.ReadBytes('\n')
			if err != nil {
				return
			}
			var req struct {
				ID   json.RawMessage `json:"id"`
				Verb string          `json:"verb"`
			}
			if json.Unmarshal(line, &req) != nil {
				return
			}
			var result any = map[string]any{}
			if req.Verb == "list-windows" {
				result = map[string]any{"windows": []map[string]any{
					{"window_id": "w1", "display_name": "fix", "foreground_cmd": "nono", "agent_state": "working", "agent_harness": "gemini-cli"},
					{"window_id": "w2", "display_name": "edit", "foreground_cmd": "vim", "agent_state": "none"},
				}}
			}
			out, _ := json.Marshal(map[string]any{"id": req.ID, "result": result})
			if _, err := server.Write(append(out, '\n')); err != nil {
				return
			}
		}
	}()

	s := loadOneSession(daemonclient.New(client, nil), "", "work")
	if s.Note != "" || len(s.Panes) != 2 {
		t.Fatalf("the session has note %q and %d panes, want no note and 2 panes", s.Note, len(s.Panes))
	}
	if s.Panes[0].Harness != "gemini-cli" || s.Panes[1].Harness != "" {
		t.Errorf("harnesses = %q, %q, want gemini-cli and none", s.Panes[0].Harness, s.Panes[1].Harness)
	}
	if got := navPaneCommand(&s, &s.Panes[0]); got != "gemini" {
		t.Errorf("agent pane command = %q, want gemini", got)
	}
}

func loadOneSession(c *daemonclient.VerbClient, host, name string) (got navSession) {
	conn := &daemonclient.Redialer{Client: c}
	navLoadMachine(context.Background(), conn, []navSession{{Host: host, Name: name}}, nil, func() bool { return false }, func(s navSession) { got = s })
	return got
}
