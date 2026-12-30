package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestMailPeerInAnotherSessionIsOpen(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	e := sidebarAgentEntry{SessionID: "here", WindowID: "w1"}
	other := sidebarAgentEntry{SessionID: "other", WindowID: "12345678-1234-1234-1234-123456789abc", Title: "Build", State: "working"}
	m.Inbox.ck.agents = []sidebarAgentEntry{e, other}
	m.AgentMail.Messages = []session.AgentMessage{{Session: "here", From: other.WindowID, FromLabel: "Previous name"}}
	for _, target := range []string{other.WindowID, other.WindowID[:8]} {
		if got := m.ckResolvePeer(e, "here", target); got.closed || got.key != agentKey(other) {
			t.Errorf("sender %q: %+v", target, got)
		}
	}
	other.Host = "remote"
	m.Inbox.ck.agents[1] = other
	if got := m.ckResolvePeer(e, "here", other.WindowID); got.key != "" {
		t.Error("matched another machine", got)
	}
	if got := m.ckResolvePeer(e, "here", "Build"); got.key != "" {
		t.Error("matched a name outside the session", got)
	}
}

func TestMailPeerInAnotherSessionWithAFilter(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	e := sidebarAgentEntry{SessionID: "here", WindowID: "w1", Title: "Review"}
	other := sidebarAgentEntry{SessionID: "other", WindowID: "12345678-first", Title: "Build", State: "working"}
	twin := sidebarAgentEntry{SessionID: "elsewhere", WindowID: "12345678-second", Title: "Tests", State: "idle"}
	m.Inbox.ck.agents = []sidebarAgentEntry{e}
	m.Inbox.agents.unfiltered = []sidebarAgentEntry{e, other, twin}
	if got := m.ckResolvePeer(e, "", other.WindowID); got.closed || got.key != agentKey(other) {
		t.Error("filter hid a live sender", got)
	}
	if got := m.ckResolvePeer(e, "", other.WindowID[:8]); !got.unknown || got.key != "" {
		t.Error("ambiguous ID resolved", got)
	}
}
