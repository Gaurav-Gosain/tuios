package session

import (
	"strconv"
	"strings"
	"testing"
)

// A host is untrusted: the agent panes a listing passes on from it are held
// to their bounds whatever it sends. Security boundary test.
func TestHostAgentPanesAreBounded(t *testing.T) {
	long := strings.Repeat("x", 5000)
	var windows []WindowSummary
	for i := range 40 {
		w := WindowSummary{ID: "w" + strconv.Itoa(i), Title: long, AgentState: "working", AgentHarness: long, AgentMessage: long}
		for j := range 20 {
			w.AgentMeta = append(w.AgentMeta, AgentMetaToken{Key: long, Value: long + strconv.Itoa(j)})
		}
		windows = append(windows, w)
	}
	windows = append([]WindowSummary{
		{ID: "\x1b[2Jbad", AgentState: "working"},
		{ID: "a\u202eb", AgentState: "working"},
		{ID: strings.Repeat("a", 65), AgentState: "working"},
		{ID: "", AgentState: "working"},
	}, windows...)
	panes := agentPanes(windows)
	if len(panes) != remoteAgentPanesMax {
		t.Fatalf("a session passed %d panes, want %d", len(panes), remoteAgentPanesMax)
	}
	for _, p := range panes {
		if !plausibleWindowID(p.ID) || !strings.HasPrefix(p.ID, "w") {
			t.Fatalf("a pane with ID %q was passed on", p.ID)
		}
		for _, s := range []string{p.Title, p.Harness, p.Message} {
			if len(s) > remoteAgentTextMax {
				t.Fatalf("a string of %d bytes was passed on", len(s))
			}
		}
		if len(p.Meta) > remoteAgentMetaMax {
			t.Fatalf("%d meta tokens were passed on", len(p.Meta))
		}
		for _, m := range p.Meta {
			if len(m.Key) > remoteAgentTextMax || len(m.Value) > remoteAgentTextMax {
				t.Fatalf("a meta token of %d and %d bytes was passed on", len(m.Key), len(m.Value))
			}
		}
	}

	var rows []remoteSessionListRow
	for i := range 40 {
		rows = append(rows, remoteSessionListRow{remoteSessionRow: remoteSessionRow{Name: "s" + strconv.Itoa(i)}, Windows: windows})
	}
	total := 0
	for _, r := range sessionRowsOut(rows) {
		total += len(r.Agents)
	}
	if total != remoteAgentHostMax {
		t.Fatalf("a host passed %d agent panes, want %d", total, remoteAgentHostMax)
	}
}

// TestHostAgentPanesCarryCompletionSeqAndLocalRows verifies that both remote
// session rows and local session rows carry per-pane agent entries with
// CompletionSeq, and that localSessionRows honors the per-host pane cap.
//
// Negative controls: dropping CompletionSeq from agentPanes leaves the field
// zero; dropping Agents from localSessionRows leaves local rows empty.
func TestHostAgentPanesCarryCompletionSeqAndLocalRows(t *testing.T) {
	windows := []WindowSummary{
		{ID: "w1", Title: "dev", AgentState: "done", CompletionSeq: 7},
		{ID: "w2", Title: "shell"},
	}
	remoteRows := sessionRowsOut([]remoteSessionListRow{{
		remoteSessionRow: remoteSessionRow{Name: "api"},
		Windows:          windows,
	}})
	if len(remoteRows) != 1 || len(remoteRows[0].Agents) != 1 {
		t.Fatalf("remote rows = %+v, want 1 row with 1 agent", remoteRows)
	}
	if got := remoteRows[0].Agents[0]; got.ID != "w1" || got.State != "done" || got.CompletionSeq != 7 {
		t.Fatalf("remote agent pane = %+v, want id=w1 state=done completion_seq=7", got)
	}

	localRows := localSessionRows([]SessionInfo{{Name: "home", WindowCount: 2, Windows: windows}})
	if len(localRows) != 1 || len(localRows[0].Agents) != 1 {
		t.Fatalf("local rows = %+v, want 1 row with 1 agent", localRows)
	}
	if got := localRows[0].Agents[0]; got.ID != "w1" || got.State != "done" || got.CompletionSeq != 7 {
		t.Fatalf("local agent pane = %+v, want id=w1 state=done completion_seq=7", got)
	}

	var many []WindowSummary
	for i := range 40 {
		many = append(many, WindowSummary{ID: "w" + strconv.Itoa(i), AgentState: "working", CompletionSeq: uint64(i + 1)})
	}
	var sessions []SessionInfo
	for i := range 40 {
		sessions = append(sessions, SessionInfo{Name: "s" + strconv.Itoa(i), Windows: many})
	}
	total := 0
	for _, r := range localSessionRows(sessions) {
		total += len(r.Agents)
	}
	if total != remoteAgentHostMax {
		t.Fatalf("localSessionRows passed %d agent panes, want %d", total, remoteAgentHostMax)
	}
}
