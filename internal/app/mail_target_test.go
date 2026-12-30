package app

import "testing"

func TestMailTargetUsesSessionBeforeOtherIDs(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	sender := sidebarAgentEntry{SessionID: "here", WindowID: "sender"}
	named := sidebarAgentEntry{SessionID: "here", WindowID: "facefeed-1234-1234-1234-123456789abc", Title: "deadbeef"}
	other := sidebarAgentEntry{SessionID: "other", WindowID: "deadbeef-1234-1234-1234-123456789abc", Title: "Build"}
	m.Inbox.ck.agents = []sidebarAgentEntry{sender, named, other}
	if got := m.ckResolvePeer(sender, "here", named.Title); got.key != agentKey(named) {
		t.Errorf("Mail to %s links to %s", named.Title, got.name)
	}
}

func TestMailTargetIsIndependentOfListOrder(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	sender := sidebarAgentEntry{SessionID: "here", WindowID: "sender"}
	other := sidebarAgentEntry{SessionID: "other", WindowID: "deadbeef-1234-1234-1234-123456789abc", Title: "Build"}
	named := sidebarAgentEntry{SessionID: "here", WindowID: "facefeed-1234-1234-1234-123456789abc", Title: other.WindowID}
	local := sidebarAgentEntry{SessionID: "here", WindowID: "deadbeef-4321-4321-4321-123456789abc", Title: "Local"}
	twin := sidebarAgentEntry{SessionID: "here", WindowID: "facefeed-4321-4321-4321-123456789abc", Title: named.Title}
	for _, agents := range [][]sidebarAgentEntry{{other, local, named}, {named, local, other}} {
		m.Inbox.ck.agents = agents
		for target, want := range map[string]sidebarAgentEntry{named.Title: named, local.WindowID[:8]: local, local.WindowID: local} {
			if got := m.ckResolvePeer(sender, "here", target); got.key != agentKey(want) {
				t.Errorf("target %q with %s first links to %q, want %q", target, agents[0].Title, got.name, want.Title)
			}
		}
		m.Inbox.ck.agents = append(agents, twin)
		if got := m.ckResolvePeer(sender, "here", named.Title); !got.unknown || got.key != "" {
			t.Errorf("ambiguous name links to %q", got.name)
		}
	}
}
