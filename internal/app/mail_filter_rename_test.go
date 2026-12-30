package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestInboxMailRenameOutsideFilter(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	e := sidebarAgentEntry{SessionID: "here", WindowID: "w1", Title: "Review"}
	peer := sidebarAgentEntry{SessionID: "other", WindowID: "12345678-1234-1234-1234-123456789abc", Title: "Build"}
	m.Inbox.ck.agents = []sidebarAgentEntry{e}
	m.Inbox.agents.unfiltered = []sidebarAgentEntry{e, peer}
	m.AgentMail.Messages = []session.AgentMessage{{Session: "here", From: peer.WindowID, To: e.WindowID, FromLabel: "Build"}}
	if got := m.ckTalkedWith(e)[0].peer.name; got != "Build" {
		t.Fatal(got)
	}
	m.Inbox.agents.unfiltered[1].Title = "Tests"
	if got := m.ckTalkedWith(e)[0].peer.name; got != "Tests" {
		t.Errorf("After the rename the contact still reads %q", got)
	}
}
