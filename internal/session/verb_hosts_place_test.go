package session

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

// TestHostSessionRowsCarryWhereTheSessionIs is #3037: the directory, branch
// and agent title a host's own session listing has reach the rows passed on
// to the rail, held to the same bounds as the rest of a host's text.
func TestHostSessionRowsCarryWhereTheSessionIs(t *testing.T) {
	long := strings.Repeat("x", 5000)
	listing := map[string]any{"sessions": []SessionInfo{
		{Name: "session-0", Dir: "talks", Branch: "main", Windows: []WindowSummary{
			{ID: "w1", AgentHarness: "claude", AgentState: "working", Title: "Fix the login bug"},
		}},
		{Name: "session-1", Dir: long, Branch: long},
	}}
	raw, err := jsonx.Marshal(listing)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := decodeHostSessions(raw)
	if err != nil {
		t.Fatal(err)
	}
	rows := sessionRowsOut(decoded)
	if len(rows) != 2 {
		t.Fatalf("ASSERTION: %d rows, want 2", len(rows))
	}
	if r := rows[0]; r.Dir != "talks" || r.Branch != "main" || r.AgentTitle != "Fix the login bug" {
		t.Errorf("ASSERTION: row passed on as dir %q, branch %q, agent title %q", r.Dir, r.Branch, r.AgentTitle)
	}
	if r := rows[1]; len(r.Dir) > remoteAgentTextMax || len(r.Branch) > remoteAgentTextMax || r.Dir == "" {
		t.Errorf("ASSERTION: a %d byte dir and %d byte branch were passed on", len(r.Dir), len(r.Branch))
	}
}
