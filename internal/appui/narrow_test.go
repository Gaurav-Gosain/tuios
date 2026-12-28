package appui

import (
	"encoding/json"
	"testing"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// TestAStepNeedsNoRead: an event about a tool changes the agent in place, so
// that a device in the background reads no list for each step.
func TestAStepNeedsNoRead(t *testing.T) {
	m := NewMobileModel(nil, nil)
	m.st.Agents = []dc.Agent{{Session: "web", Window: "w1", State: dc.AgentWorking}}
	before := m.State().Agents
	for _, tc := range []struct{ kind, tool, target, want string }{
		{"tool", "Bash", "go test", "Bash: go test"},
		{"tool_done", "Bash", "go test", "Bash: go test"},
		{"tool", "TodoWrite", "", "TodoWrite"},
		{"turn_end", "", "", ""},
	} {
		raw, _ := json.Marshal(map[string]any{"type": dc.EventAgentActivity, "entry": map[string]string{"kind": tc.kind, "tool": tc.tool, "target": tc.target}})
		if lists := m.Apply(dc.Event{Type: dc.EventAgentActivity, Session: "web", Window: "w1", Raw: raw}); lists != 0 {
			t.Fatalf("%s reads the lists %b", tc.kind, lists)
		}
		if got, _ := m.State().Agents[0].Meta[MetaNow].(string); got != tc.want {
			t.Fatalf("after %s the agent does %q, want %q", tc.kind, got, tc.want)
		}
	}
	if before[0].Meta != nil {
		t.Fatal("a state that was read before changes")
	}
}
