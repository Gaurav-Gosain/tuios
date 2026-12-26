package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/sessiontree"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

func hostAgentOS(t *testing.T, status federation.Status, states ...string) *OS {
	t.Helper()
	m := sidebarTestOS(t, 120, 40, "left")
	m.SessionName = "home"

	sessions := make([]FederationSession, 0, len(states))
	for i, st := range states {
		sessions = append(sessions, FederationSession{
			Name:        string(rune('a'+i)) + "-session",
			WindowCount: 1,
			AgentState:  st,
		})
	}
	m.applyFederationSnapshot(FederationHostsMsg{
		Configured: 1,
		Snapshot: FederationSnapshot{Hosts: []FederationHost{
			{
				Name:     federation.LocalHostName,
				Status:   string(federation.StatusUp),
				Sessions: []FederationSession{{Name: "home", WindowCount: 1}},
			},
			{Name: "build", Status: string(status), Sessions: sessions},
		}},
	})
	return m
}

func remoteNode(t *testing.T, m *OS, name string) sessiontree.Node {
	t.Helper()
	for _, n := range m.hostGroupNodes() {
		if n.Kind == sessiontree.KindSession && strings.Contains(n.ID, name) {
			return n
		}
	}
	t.Fatalf("no row for %q among the machine's sessions", name)
	return sessiontree.Node{}
}

// TestASessionOnAnotherMachineWearsItsAgentGlyph.
//
// Negative control: dropping AgentState from the node in hostGroupNodes leaves
// the row with no state and this fails.
func TestASessionOnAnotherMachineWearsItsAgentGlyph(t *testing.T) {
	m := hostAgentOS(t, federation.StatusUp, "needs_input")

	node := remoteNode(t, m, "a-session")
	if node.AgentState != "needs_input" {
		t.Fatalf("a session on another machine reports state %q", node.AgentState)
	}
	if agentStateIndicator(node.AgentState) == "" {
		t.Fatal("ASSERTION: that state has no glyph, so drawing it proves nothing")
	}
}

// TestAMachineThatDidNotAnswerDrawsNoGlyph. Its rows are the last listing that
// arrived, so a glyph on them reports what a pane was doing at a moment that
// has passed, on a machine nobody can reach to check.
//
// Negative control: removing the hostIsUp check from the row's glyph fails
// here with the cached alarm still drawn.
func TestAMachineThatDidNotAnswerDrawsNoGlyph(t *testing.T) {
	m := hostAgentOS(t, federation.StatusUnreachable, "needs_input")

	node := remoteNode(t, m, "a-session")
	pal := theme.UIPtr()
	row := m.sidebarRemoteSessionRow(node, 40, sidebarVariantFull, pal, sidebarRowState{}, true)

	if strings.Contains(row, agentStateIndicator("needs_input")) {
		t.Errorf("a machine that is not answering still draws an alarm: %q", row)
	}
}

// TestAMachineHeaderCountsTheSessionsThatWantAPerson, so a folded group still
// says there is something under it.
//
// Negative control: dropping the blocked case from sidebarHostRow's switch
// fails here, drawing the session count instead.
func TestAMachineHeaderCountsTheSessionsThatWantAPerson(t *testing.T) {
	m := hostAgentOS(t, federation.StatusUp, "needs_input", "working", "errored")

	blocked, worst := m.hostAttention("build")
	if blocked != 2 {
		t.Errorf("%d of build's sessions want a person, want 2", blocked)
	}
	if worst != "errored" {
		t.Errorf("the header's worst state is %q, want errored", worst)
	}

	for _, collapsed := range []bool{false, true} {
		node := m.hostGroupNodes()[0]
		pal := theme.UIPtr()
		row := m.sidebarHostRow(node, 40, pal, "", sidebarRowState{}, collapsed)
		want := "2" + agentStateIndicator("errored")
		if !strings.Contains(row, want) {
			t.Errorf("collapsed=%v: the machine header does not carry %q: %q", collapsed, want, row)
		}
	}
}

// A daemon that predates done_seen cannot tell us that anyone saw the turn.
func TestAnOlderHostLeavesFinishedTurnsUnread(t *testing.T) {
	m := hostAgentOS(t, federation.StatusUp, "done")

	node := remoteNode(t, m, "a-session")
	if node.DoneSeen {
		t.Error("a pane on another machine is marked as one this client has looked at")
	}
	if sessiontree.AgentRank(node.AgentState, node.DoneSeen) != sessiontree.AgentRank("done", false) {
		t.Error("a finished agent on another machine does not rank as unread")
	}
}

func TestHostRowsFollowTheOwningDaemon(t *testing.T) {
	m := hostAgentOS(t, federation.StatusUp, "done")
	for i := range m.FederationHosts {
		s := &m.FederationHosts[i].Sessions[0]
		s.AgentState = "done"
		s.DoneSeen = true
		s.Agents = []FederationAgent{{ID: "w1", State: "done", DoneSeen: true}}
	}
	for _, attached := range []string{"", "build"} {
		m.AttachedHost = attached
		name := "a-session"
		if attached != "" {
			name = "home"
		}
		node := remoteNode(t, m, name)
		if !node.DoneSeen || sidebarGlyphState(node.AgentState, node.DoneSeen) != "idle" {
			t.Errorf("the session %q is unread", name)
		}
		if rows := m.remoteAgentEntries(); len(rows) != 1 || !rows[0].DoneSeen {
			t.Errorf("the agent in %q is unread", name)
		}
	}
}

// TestSeenDoneAgentOnAnotherMachineReadsAsSeen verifies that a finished pane
// its own daemon reports as seen reads as seen in the sessions rail, the host
// header, the global header and the agents view, from either machine.
//
// Negative control: leaving DoneSeen out of the host node draws the header of
// quiet-box as unread.
func TestSeenDoneAgentOnAnotherMachineReadsAsSeen(t *testing.T) {
	m := sidebarTestOS(t, 120, 40, "left")
	m.SessionName = "home"

	m.applyFederationSnapshot(FederationHostsMsg{
		Configured: 2,
		Snapshot: FederationSnapshot{Hosts: []FederationHost{
			{
				Name:   federation.LocalHostName,
				Status: string(federation.StatusUp),
				Listed: true,
				Sessions: []FederationSession{
					{
						Name:        "home",
						WindowCount: 1,
						DoneSeen:    true,
						AgentState:  "done",
						Agents: []FederationAgent{
							{ID: "w-local-done", Title: "local-done", State: "done", DoneSeen: true},
						},
					},
				},
			},
			{
				Name:   "build",
				Status: string(federation.StatusUp),
				Listed: true,
				Sessions: []FederationSession{
					{
						Name:        "seen-only",
						WindowCount: 1,
						DoneSeen:    true,
						AgentState:  "done",
						Agents: []FederationAgent{
							{ID: "w-seen", Title: "seen", State: "done", DoneSeen: true},
						},
					},
					{
						Name:        "unseen-only",
						WindowCount: 1,
						AgentState:  "done",
						Agents: []FederationAgent{
							{ID: "w-unseen", Title: "unseen", State: "done"},
						},
					},
					{
						Name:        "seen-and-working",
						WindowCount: 2,
						AgentState:  "working",
						Agents: []FederationAgent{
							{ID: "w-seen", Title: "seen", State: "done", DoneSeen: true},
							{ID: "w-work", Title: "work", State: "working"},
						},
					},
					{
						Name:        "capped-alarm",
						WindowCount: 40,
						AgentState:  "errored",
						Agents: []FederationAgent{
							{ID: "w-idle", Title: "idle", State: "idle"},
						},
					},
				},
			},
			{
				Name:   "quiet-box",
				Status: string(federation.StatusUp),
				Listed: true,
				Sessions: []FederationSession{
					{
						Name:        "all-seen",
						WindowCount: 1,
						DoneSeen:    true,
						AgentState:  "done",
						Agents: []FederationAgent{
							{ID: "w-seen", Title: "seen", State: "done", DoneSeen: true},
						},
					},
				},
			},
		}},
	})

	pal := theme.UIPtr()
	doneGlyph := agentStateIndicator("done")
	idleGlyph := agentStateIndicator("idle")

	seenNode := remoteNode(t, m, "seen-only")
	if seenNode.AgentState != "done" || !seenNode.DoneSeen {
		t.Fatalf("seen-only = (%q, seen=%v), want (done, true)", seenNode.AgentState, seenNode.DoneSeen)
	}
	seenRow := m.sidebarRemoteSessionRow(seenNode, 40, sidebarVariantFull, pal, sidebarRowState{}, true)
	if strings.Contains(seenRow, doneGlyph) || !strings.Contains(seenRow, idleGlyph) {
		t.Errorf("seen remote session row drew unread glyph: %q", seenRow)
	}

	unseenNode := remoteNode(t, m, "unseen-only")
	if unseenNode.AgentState != "done" || unseenNode.DoneSeen {
		t.Fatalf("unseen-only = (%q, seen=%v), want (done, false)", unseenNode.AgentState, unseenNode.DoneSeen)
	}
	unseenRow := m.sidebarRemoteSessionRow(unseenNode, 40, sidebarVariantFull, pal, sidebarRowState{}, true)
	if !strings.Contains(unseenRow, doneGlyph) {
		t.Errorf("unseen remote session row did not draw done glyph: %q", unseenRow)
	}

	mixed := remoteNode(t, m, "seen-and-working")
	if mixed.AgentState != "working" {
		t.Errorf("seen-and-working = (%q, seen=%v), want working to outrank seen done", mixed.AgentState, mixed.DoneSeen)
	}

	capped := remoteNode(t, m, "capped-alarm")
	if capped.AgentState != "errored" {
		t.Errorf("capped-alarm = %q, want errored preserved even when Agents was truncated", capped.AgentState)
	}

	var quietHeader sessiontree.Node
	for _, n := range m.hostGroupNodes() {
		if n.Kind == sessiontree.KindHost && n.Host == "quiet-box" {
			quietHeader = n
		}
	}
	if quietHeader.AgentState != "done" || !quietHeader.DoneSeen {
		t.Errorf("quiet-box host header = (%q, seen=%v), want (done, true)", quietHeader.AgentState, quietHeader.DoneSeen)
	}

	globalHeader := m.globalGroupHeader([]sessiontree.Node{{Kind: sessiontree.KindSession, AgentState: "done", DoneSeen: true}})
	if globalHeader.AgentState != "done" || !globalHeader.DoneSeen {
		t.Errorf("global header = (%q, seen=%v), want (done, true)", globalHeader.AgentState, globalHeader.DoneSeen)
	}

	remoteAgents := m.remoteAgentEntries()
	seenEntryFound, unseenEntryFound := false, false
	for _, e := range remoteAgents {
		switch e.WindowID {
		case "w-seen":
			seenEntryFound = true
			if e.State != "done" || !e.DoneSeen {
				t.Errorf("remoteAgentEntries w-seen = (%q, seen=%v), want (done, true)", e.State, e.DoneSeen)
			}
		case "w-unseen":
			unseenEntryFound = true
			if e.State != "done" || e.DoneSeen {
				t.Errorf("remoteAgentEntries w-unseen = (%q, seen=%v), want (done, false)", e.State, e.DoneSeen)
			}
		}
	}
	if !seenEntryFound || !unseenEntryFound {
		t.Fatalf("remoteAgentEntries missing expected entries: seen=%v unseen=%v", seenEntryFound, unseenEntryFound)
	}

	m.AttachedHost = "build"
	localFromRemote := remoteNode(t, m, "home")
	if localFromRemote.AgentState != "done" || !localFromRemote.DoneSeen {
		t.Errorf("local session viewed while attached to build = (%q, seen=%v), want (done, true)",
			localFromRemote.AgentState, localFromRemote.DoneSeen)
	}
}
