package session

import (
	"strconv"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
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

func TestHostSessionRanksTheLatestSeenTurn(t *testing.T) {
	s := &Session{state: &SessionState{Windows: []WindowState{
		{ID: "agent", AgentState: AgentStateDone, CompletionSeq: 1},
		{ID: "other", AgentState: AgentStateWorking},
	}}}
	check := func(want string) {
		t.Helper()
		raw, err := jsonx.Marshal(map[string]any{"sessions": []SessionInfo{{Name: "build", Windows: s.windowSummaries()}}})
		if err != nil {
			t.Fatal(err)
		}
		listing, err := decodeHostSessions(raw)
		if err != nil {
			t.Fatal(err)
		}
		if got := sessionRowsOut(listing)[0].AgentState; got != want {
			t.Errorf("host shows %q, want %q", got, want)
		}
	}
	check("done")
	s.MarkCompletionSeen("agent")
	check("working")
	s.MarkCompletionUnseen("agent")
	check("done")
	s.MarkCompletionSeen("agent")
	s.state.Windows[0].CompletionSeq++
	check("done")
}
