package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

func listingOf(name string, ids ...string) *session.TUIClient {
	c := session.NewTUIClient()
	windows := make([]session.WindowSummary, 0, len(ids))
	for _, id := range ids {
		windows = append(windows, session.WindowSummary{ID: id, Title: id})
	}
	c.UpdateSessionCache([]session.SessionInfo{
		{Name: name, WindowCount: len(windows), Windows: windows},
	})
	return c
}

// TestPruneHoldsOffWhileTheListingIsIncomplete: the union is only complete when
// the listing can account for every session's windows. Standalone knows nothing
// about other sessions, an older daemon sends a count with no summaries, and a
// cache from before a session switch has not caught up; pruning against any of
// them would take live panes' colours with it.
func TestPruneHoldsOffWhileTheListingIsIncomplete(t *testing.T) {
	withSidebar(t, true, "left", config.SidebarDefaultWidth)

	cases := map[string]func() *session.TUIClient{
		"no daemon": func() *session.TUIClient { return nil },
		"windows not fetched yet": func() *session.TUIClient {
			c := session.NewTUIClient()
			c.UpdateSessionCache([]session.SessionInfo{
				{Name: "s", WindowCount: 1, Windows: []session.WindowSummary{{ID: "w1"}}},
				{Name: "other", WindowCount: 2},
			})
			return c
		},
		"attached session not listed yet": func() *session.TUIClient {
			return listingOf("other", "f1")
		},
	}
	for name, build := range cases {
		t.Run(name, func(t *testing.T) {
			m := &OS{
				Settings:     config.Global,
				Windows:      []*terminal.Window{{ID: "w1", CustomName: "one"}},
				Width:        120,
				Height:       40,
				SessionName:  "s",
				DaemonClient: build(),
			}
			m.SetWindowAccent("elsewhere", SlotAccent(2))
			m.markAgentSeen("elsewhere")

			m.pruneWindowKeyedState()

			if _, ok := m.WindowAccent("elsewhere"); !ok {
				t.Error("accent dropped against a listing that cannot say what exists")
			}
			if !m.agentSeen("elsewhere", 0) {
				t.Error("unread bit dropped against a listing that cannot say what exists")
			}
		})
	}
}

// TestPruneRefusesAnotherDaemonsState is the guard on the one configuration
// where pruning would destroy user data rather than tidy it.
//
// Window IDs are unique within a daemon, and the state file is keyed by the XDG
// state directory, so two daemons on different sockets sharing one state
// directory each hold IDs the other's listing cannot account for. Without the
// socket check each would read the other's live panes as dead and delete their
// colours, which is worse than the leak the prune exists to fix.
func TestPruneRefusesAnotherDaemonsState(t *testing.T) {
	withSidebar(t, true, "left", config.SidebarDefaultWidth)

	m := &OS{
		Settings:     config.Global,
		Windows:      []*terminal.Window{{ID: "w1", CustomName: "one"}},
		Width:        120,
		Height:       40,
		SessionName:  "s",
		DaemonClient: listingOf("s", "w1"),
		SidebarAccents: map[string]Accent{
			"w1":      SlotAccent(2),
			"foreign": SlotAccent(3),
		},
		SidebarAgentSeen:   map[string]bool{"foreign": true},
		sidebarStateSocket: "/nonexistent/other-daemon.sock",
	}

	m.pruneWindowKeyedState()

	if _, ok := m.SidebarAccents["foreign"]; !ok {
		t.Error("prune deleted an accent belonging to another daemon's window")
	}
	if !m.SidebarAgentSeen["foreign"] {
		t.Error("prune deleted an unread bit belonging to another daemon's window")
	}
	if _, ok := m.SidebarAccents["w1"]; !ok {
		t.Error("prune deleted a live window's accent")
	}
}

// TestClientWindowStateDoesNotOutliveTheWindows is the leak guard for the two
// client-side maps keyed by window ID. Both are persisted, so an entry a closed
// pane leaves behind is not merely resident: it is reloaded every start, and the
// rail's signature folds every unread bit on every frame.
func TestClientWindowStateDoesNotOutliveTheWindows(t *testing.T) {
	withSidebar(t, true, "left", config.SidebarDefaultWidth)

	m := &OS{
		Settings: config.Global,
		Windows: []*terminal.Window{
			{ID: "w1", CustomName: "one", AgentState: "done"},
			{ID: "w2", CustomName: "two", AgentState: "done"},
			{ID: "w3", CustomName: "three", AgentState: "done"},
		},
		FocusedWindow: 0,
		Width:         120,
		Height:        40,
		SessionName:   "s",
		DaemonClient:  listingOf("s", "w1", "w2", "w3"),
	}
	for _, w := range m.Windows {
		m.SetWindowAccent(w.ID, SlotAccent(3))
		m.markAgentSeen(w.ID)
	}

	m.DeleteWindow(2)
	if err := m.ApplyStateSync(&session.SessionState{
		Name:            "s",
		FocusedWindowID: "w1",
		Windows:         []session.WindowState{{ID: "w1", Workspace: 1, AgentState: session.AgentStateDone}},
	}); err != nil {
		t.Fatalf("ApplyStateSync: %v", err)
	}
	if len(m.Windows) != 1 || m.Windows[0].ID != "w1" {
		t.Fatalf("windows = %d, want only w1", len(m.Windows))
	}

	m.DaemonClient.UpdateSessionCache([]session.SessionInfo{
		{Name: "s", WindowCount: 1, Windows: []session.WindowSummary{{ID: "w1"}}},
	})
	m.Update(ForeignSessionRefreshTickMsg{})

	for _, id := range []string{"w2", "w3"} {
		if _, ok := m.WindowAccent(id); ok {
			t.Errorf("accent for closed window %s survived", id)
		}
		if m.agentSeen(id, 0) {
			t.Errorf("unread bit for closed window %s survived", id)
		}
	}
	if _, ok := m.WindowAccent("w1"); !ok {
		t.Error("the live window lost its accent")
	}
	if !m.agentSeen("w1", 0) {
		t.Error("the live window lost its unread bit")
	}
}

// TestForeignSessionStateSurvivesThePrune holds the line the prune must not
// cross: a pane of a session this client is not attached to is ranked and
// coloured out of the same two maps, so it counts as known even though it is
// not in m.Windows.
func TestForeignSessionStateSurvivesThePrune(t *testing.T) {
	withSidebar(t, true, "left", config.SidebarDefaultWidth)

	client := session.NewTUIClient()
	client.UpdateSessionCache([]session.SessionInfo{
		{Name: "s", WindowCount: 1, Windows: []session.WindowSummary{{ID: "w1", Title: "one"}}},
		{Name: "other", WindowCount: 1, Windows: []session.WindowSummary{{ID: "f1", Title: "far"}}},
	})
	m := &OS{
		Settings:      config.Global,
		Windows:       []*terminal.Window{{ID: "w1", CustomName: "one", AgentState: "done"}},
		FocusedWindow: 0,
		Width:         120,
		Height:        40,
		SessionName:   "s",
		DaemonClient:  client,
	}
	m.SetWindowAccent("f1", SlotAccent(5))
	m.markAgentSeen("f1")
	m.SetWindowAccent("gone", SlotAccent(6))
	m.markAgentSeen("gone")

	m.pruneWindowKeyedState()

	if _, ok := m.WindowAccent("f1"); !ok {
		t.Error("a foreign session's pane lost its accent")
	}
	if !m.agentSeen("f1", 0) {
		t.Error("a foreign session's pane lost its unread bit")
	}
	if _, ok := m.WindowAccent("gone"); ok {
		t.Error("a window no session knows about kept its accent")
	}
	if m.agentSeen("gone", 0) {
		t.Error("a window no session knows about kept its unread bit")
	}
}

// TestRemoteAgentSeenStateSurvivesPruneAndDetachReattach verifies that seen
// bits for panes on other machines survive pruning across host switches,
// transient host outages, and detach/re-attach startup before the first
// federation snapshot arrives, while genuinely closed panes are still pruned
// once every host has answered.
//
// Negative controls: dropping any of the four guards in knownWindowIDs
// (AttachedHost, federationPolling && federationGen == 0, !h.Listed, or adding
// remote agent IDs to known) fails its matching subtest below.
func TestRemoteAgentSeenStateSurvivesPruneAndDetachReattach(t *testing.T) {
	withSidebar(t, true, "left", config.SidebarDefaultWidth)

	baseModel := func() *OS {
		m := &OS{
			Settings:      config.Global,
			Windows:       []*terminal.Window{{ID: "w1", CustomName: "one", AgentState: "done"}},
			FocusedWindow: 0,
			Width:         120,
			Height:        40,
			SessionName:   "s",
			DaemonClient:  listingOf("s", "w1"),
		}
		m.markAgentSeen("w1")
		m.markAgentSeenSeq("w1", 2)
		m.markAgentSeen("r1")
		m.markAgentSeenSeq("r1", 14)
		m.markAgentSeen("gone")
		m.markAgentSeenSeq("gone", 1)
		return m
	}

	t.Run("holds off on startup before first federation snapshot", func(t *testing.T) {
		m := baseModel()
		m.federationPolling = true

		m.pruneWindowKeyedState()

		if !m.agentSeen("r1", 0) || m.SidebarAgentSeenSeq["r1"] != 14 {
			t.Fatalf("startup prune wiped remote seen state before FederationHostsMsg: seen=%v seq=%d",
				m.agentSeen("r1", 0), m.SidebarAgentSeenSeq["r1"])
		}
	})

	t.Run("holds off while attached to another machine", func(t *testing.T) {
		m := baseModel()
		m.AttachedHost = "build"

		m.pruneWindowKeyedState()

		if !m.agentSeen("w1", 0) || !m.agentSeen("r1", 0) {
			t.Fatalf("prune while attached to another machine dropped seen state: w1=%v r1=%v",
				m.agentSeen("w1", 0), m.agentSeen("r1", 0))
		}
	})

	t.Run("holds off when a configured host is not listed", func(t *testing.T) {
		m := baseModel()
		m.applyFederationSnapshot(FederationHostsMsg{
			Configured: 1,
			Snapshot: FederationSnapshot{Hosts: []FederationHost{
				{Name: federation.LocalHostName, Status: string(federation.StatusUp), Listed: true},
				{Name: "build", Status: string(federation.StatusUnreachable), Listed: false},
			}},
		})

		m.pruneWindowKeyedState()

		if !m.agentSeen("r1", 0) || m.SidebarAgentSeenSeq["r1"] != 14 {
			t.Fatalf("prune during host outage wiped remote seen state: seen=%v seq=%d",
				m.agentSeen("r1", 0), m.SidebarAgentSeenSeq["r1"])
		}
	})

	t.Run("holds off when a host omits pane agents", func(t *testing.T) {
		m := baseModel()
		m.applyFederationSnapshot(FederationHostsMsg{
			Configured: 1,
			Snapshot: FederationSnapshot{Hosts: []FederationHost{
				{Name: federation.LocalHostName, Status: string(federation.StatusUp), Listed: true},
				{
					Name:   "build",
					Status: string(federation.StatusUp),
					Listed: true,
					Sessions: []FederationSession{
						{Name: "dev", WindowCount: 1, AgentState: "done"},
					},
				},
			}},
		})

		m.pruneWindowKeyedState()

		if !m.agentSeen("r1", 0) || m.SidebarAgentSeenSeq["r1"] != 14 {
			t.Fatalf("prune against old remote daemon without Agents wiped remote seen state: seen=%v seq=%d",
				m.agentSeen("r1", 0), m.SidebarAgentSeenSeq["r1"])
		}
	})

	t.Run("keeps live remote agent and prunes closed pane once all hosts list", func(t *testing.T) {
		m := baseModel()
		m.applyFederationSnapshot(FederationHostsMsg{
			Configured: 1,
			Snapshot: FederationSnapshot{Hosts: []FederationHost{
				{Name: federation.LocalHostName, Status: string(federation.StatusUp), Listed: true},
				{
					Name:   "build",
					Status: string(federation.StatusUp),
					Listed: true,
					Sessions: []FederationSession{
						{
							Name:        "dev",
							WindowCount: 1,
							AgentState:  "done",
							Agents: []FederationAgent{
								{ID: "r1", Title: "dev", State: "done", DoneSeen: true},
							},
						},
					},
				},
			}},
		})

		m.pruneWindowKeyedState()

		if !m.agentSeen("r1", 0) || m.SidebarAgentSeenSeq["r1"] != 14 {
			t.Fatalf("live remote agent lost seen state: seen=%v seq=%d",
				m.agentSeen("r1", 0), m.SidebarAgentSeenSeq["r1"])
		}
		if !m.agentSeen("w1", 0) {
			t.Error("live local window lost seen state")
		}
		if m.agentSeen("gone", 0) || m.SidebarAgentSeenSeq["gone"] != 0 {
			t.Errorf("closed window kept seen state: seen=%v seq=%d",
				m.agentSeen("gone", 0), m.SidebarAgentSeenSeq["gone"])
		}
	})

	t.Run("persists remote seen state across detach and re-attach", func(t *testing.T) {
		before := baseModel()
		_ = before.ownsSidebarState()
		before.saveSidebarState()

		reattached := &OS{
			Settings:          config.Global,
			Windows:           []*terminal.Window{{ID: "w1", CustomName: "one", AgentState: "done"}},
			FocusedWindow:     0,
			Width:             120,
			Height:            40,
			SessionName:       "s",
			DaemonClient:      listingOf("s", "w1"),
			federationPolling: true,
		}
		reattached.loadSidebarState()

		reattached.Update(foreignSessionsChangedMsg{})

		reattached.applyFederationSnapshot(FederationHostsMsg{
			Configured: 1,
			Snapshot: FederationSnapshot{Hosts: []FederationHost{
				{Name: federation.LocalHostName, Status: string(federation.StatusUp), Listed: true},
				{
					Name:   "build",
					Status: string(federation.StatusUp),
					Listed: true,
					Sessions: []FederationSession{
						{
							DoneSeen:    true,
							Name:        "dev",
							WindowCount: 1,
							AgentState:  "done",
							Agents: []FederationAgent{
								{ID: "r1", Title: "dev", State: "done", DoneSeen: true},
							},
						},
					},
				},
			}},
		})

		node := remoteNode(t, reattached, "dev")
		if node.AgentState != "done" || !node.DoneSeen {
			t.Fatalf("after detach and re-attach, remote session = (%q, seen=%v), want (done, true)",
				node.AgentState, node.DoneSeen)
		}
	})
}
