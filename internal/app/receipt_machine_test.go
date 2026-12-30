package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

func TestMailPeerReceiptUsesItsOwnMachine(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	sender := sidebarAgentEntry{SessionID: "home", WindowID: "sender"}
	m.AgentMail.Messages = []session.AgentMessage{
		{Session: "home", ID: 7, From: "sender", To: "local", ReadAt: 1234000000},
		{Session: "home", ID: 8, From: "local", To: "sender", ReplyTo: 7, Text: "Local reply"},
	}
	card := func(target, output string) string {
		t.Helper()
		calls := transcriptview.AgentCallsOf("Bash", "tuios send-agent-message "+target+" status", nil)
		if len(calls) != 1 {
			t.Fatalf("No send call for %s", target)
		}
		lines := m.ckTalkCard(m.cockpitLook(), sender, &agentThread{}, threadEntry{ID: "send", Status: "ok", Calls: calls}, threadEntry{Text: output}, 120, true)
		var card strings.Builder
		for _, line := range lines {
			for _, seg := range line.segs {
				card.WriteString(seg.t)
			}
			for _, seg := range line.right {
				card.WriteString(seg.t)
			}
			card.WriteByte('\n')
		}
		return card.String()
	}
	if got := card("-w local", "message 7 delivered to Local (local)"); !strings.Contains(got, "Local reply") {
		t.Fatal(got)
	}
	for _, target := range []string{"-s build:far -w worker", "-w build:far:worker"} {
		for _, output := range []string{"Message 7 is in the mailbox for Worker (worker) on build.", "message 7 delivered to Worker (worker) on build"} {
			got := card(target, output)
			if strings.Contains(got, "read ") || strings.Contains(got, "Local reply") {
				t.Errorf("The card for %s uses local mail after %q.\n%s", target, output, got)
			}
		}
	}
}
