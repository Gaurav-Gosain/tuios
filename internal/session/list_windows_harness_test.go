package session

import "testing"

// TestWindowStateToDataCarriesHarness: list-windows names the harness of an
// agent pane, so a client can label it by the agent rather than by the
// foreground process, which is the sandbox wrapper for a sandboxed agent.
func TestWindowStateToDataCarriesHarness(t *testing.T) {
	st := &SessionState{Windows: []WindowState{
		{ID: "w1", ForegroundCmd: "nono", AgentHarness: "claude-code"},
		{ID: "w2", ForegroundCmd: "vim"},
	}}
	if got := windowStateToData(st, 0)["agent_harness"]; got != "claude-code" {
		t.Errorf("agent pane: agent_harness = %v, want claude-code", got)
	}
	if got, ok := windowStateToData(st, 1)["agent_harness"]; ok {
		t.Errorf("plain pane: agent_harness = %v, want it omitted", got)
	}
}
