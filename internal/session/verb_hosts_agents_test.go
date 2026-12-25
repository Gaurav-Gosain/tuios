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

// TestLocalSessionRowsCarryAgentPanes verifies that both remote and local
// session rows carry their agent panes, and that localSessionRows honors the
// per-host pane cap.
//
// Negative control: dropping Agents from localSessionRows leaves local rows
// empty.
func TestLocalSessionRowsCarryAgentPanes(t *testing.T) {
	windows := []WindowSummary{
		{ID: "w1", Title: "dev", AgentState: "done"},
		{ID: "w2", Title: "shell"},
	}
	remoteRows := sessionRowsOut([]remoteSessionListRow{{
		remoteSessionRow: remoteSessionRow{Name: "api"},
		Windows:          windows,
	}})
	if len(remoteRows) != 1 || len(remoteRows[0].Agents) != 1 {
		t.Fatalf("remote rows = %+v, want 1 row with 1 agent", remoteRows)
	}
	if got := remoteRows[0].Agents[0]; got.ID != "w1" || got.State != "done" {
		t.Fatalf("remote agent pane = %+v, want id=w1 state=done", got)
	}

	localRows := localSessionRows([]SessionInfo{{Name: "home", WindowCount: 2, Windows: windows}})
	if len(localRows) != 1 || len(localRows[0].Agents) != 1 {
		t.Fatalf("local rows = %+v, want 1 row with 1 agent", localRows)
	}
	if got := localRows[0].Agents[0]; got.ID != "w1" || got.State != "done" {
		t.Fatalf("local agent pane = %+v, want id=w1 state=done", got)
	}

	var many []WindowSummary
	for i := range 40 {
		many = append(many, WindowSummary{ID: "w" + strconv.Itoa(i), AgentState: "working"})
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

// TestATurnThatEndsIdleIsUnreadOnAnotherMachine: an agent that rests on idle
// has finished a turn as much as one that rests on done. An older daemon does
// not say whether anyone saw it, so its idle panes stay idle.
func TestATurnThatEndsIdleIsUnreadOnAnotherMachine(t *testing.T) {
	s := &Session{state: &SessionState{Windows: []WindowState{{ID: "agent", AgentState: AgentStateIdle, CompletionSeq: 2}}}}
	check := func(when, want string, windows []WindowSummary) {
		t.Helper()
		row := localSessionRows([]SessionInfo{{Name: "home", Windows: windows}})[0]
		if row.AgentState != want || row.DoneSeen || row.Agents[0].State != want {
			t.Errorf("%s: the session reads %q (seen %v), its pane %q, want %q", when, row.AgentState, row.DoneSeen, row.Agents[0].State, want)
		}
	}
	check("not seen", "done", s.windowSummaries())
	older := s.windowSummaries()
	older[0].FinishedUnread = false
	check("an older daemon", "idle", older)
	s.MarkCompletionSeen("agent")
	check("seen", "idle", s.windowSummaries())
}
