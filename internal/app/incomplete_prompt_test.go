package app

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

// TestTheCardSaysThatAPromptIsNotComplete: the card and the peek of a prompt
// say when tuios cannot see all of it. A complete prompt has no such line. The
// person can answer both.
//
// Negative control: with the partial case removed from inboxDetailExtra, the
// card has no such line.
func TestTheCardSaysThatAPromptIsNotComplete(t *testing.T) {
	const words = "This text can be incomplete."
	for name, pk := range map[string]session.PromptPeek{
		"claude":      {Harness: "claude-code", Lines: []string{" │ rm -rf build", " Do you want to proceed?"}, Actions: []string{"approve", "deny"}},
		"antigravity": {Harness: "antigravity", Detail: []string{"rm -rf build"}, Actions: []string{"approve", "deny", "text"}},
	} {
		for _, partial := range []bool{true, false} {
			pk := pk
			pk.Found, pk.Answerable, pk.Blocked, pk.PromptID, pk.Partial = true, true, true, "abc123", partial
			m := peekOS(t, &fakeDaemon{peeks: []session.PromptPeek{pk}})
			it := item("1", session.AttentionApproval, "work", "w-9", "Bash command", 1)
			m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{it}})
			m.OpenInbox("")
			m.Inbox.approvals.question = inboxQuestionView{itemID: it.ID, summary: it.Summary, loading: true}
			card := pk
			m.applyInboxQuestionPeek(InboxQuestionPeekMsg{ItemID: it.ID, Summary: it.Summary, Peek: &card})
			frame, _, _ := m.renderInbox()
			if got := strings.Contains(ansi.Strip(frame), words); got != partial {
				t.Errorf("%s, partial %v: the card says so: %v\n%s", name, partial, got, ansi.Strip(frame))
			}
			body, _, _ := m.renderInboxPeek(&inboxPeek{Item: it, Peek: &pk}, time.Now(), 100, m.Height)
			if got := strings.Contains(ansi.Strip(body), words); got != partial {
				t.Errorf("%s, partial %v: the peek says so: %v\n%s", name, partial, got, ansi.Strip(body))
			}
		}
	}
}
