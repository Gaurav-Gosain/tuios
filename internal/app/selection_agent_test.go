package app

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/harness"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestInboxReplacementOnSameAgent(t *testing.T) {
	m := crewMapOS(t, 120, 30, crewStar(4))
	m.crewShow(false)
	a := item("old", session.AttentionNotice, "s", "agent-3", "First", 1)
	b := item("new", session.AttentionNotice, "s", "agent-3", "Second", 2)
	m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{a}})
	m.OpenInboxOn(a.ID)
	m.renderInbox()
	if m.Inbox.ck.akey == "" || m.Inbox.SelectedID != a.ID {
		t.Fatal("Missing agent")
	}
	m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{b}})
	m.CockpitSync()
	if it, ok := m.inboxSelected(); ok {
		t.Errorf("A new notice took the selection for %s: %s", a.ID, it.ID)
	}
}

func TestCockpitFollowPaneAnswer(t *testing.T) {
	for _, tc := range []struct {
		name                         string
		eventFirst, refused, timeout bool
		update, moved, unlisted, gap bool
	}{
		{name: "reply first"},
		{name: "event first", eventFirst: true},
		{name: "agent row between prompts", gap: true},
		{name: "agent list arrives late", unlisted: true},
		{name: "same item with a new sequence", update: true},
		{name: "moved before reply", eventFirst: true, moved: true},
		{name: "changed elsewhere", eventFirst: true, refused: true},
		{name: "timed out", timeout: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var m *OS
			if tc.unlisted {
				m = inboxOS(t, zeroSettle())
				m.Width, m.Height = 120, 30
			} else {
				m = crewMapOS(t, 120, 30, crewStar(4))
				m.crewShow(false)
			}
			now := time.Now().UnixNano()
			first := item("a", session.AttentionApproval, "s", "agent-1", "Create file", now)
			next := item("b", session.AttentionQuestion, "s", "agent-1", "Choose a color", now+1)
			other := item("c", session.AttentionQuestion, "s", "agent-2", "Continue?", now-1)
			if tc.update {
				next.ID, next.Seq = first.ID, first.Seq+1
			}
			peek := claudePeek("create")
			peek.Session, peek.Window = first.Session, first.Window
			f := &fakeDaemon{peeks: []session.PromptPeek{peek}}
			f.respond = func(map[string]any) (json.RawMessage, error) {
				if tc.refused {
					return nil, &session.VerbCallError{Code: session.ErrVerbPromptChanged}
				}
				settled := "prompt"
				if tc.timeout {
					settled = "timeout"
				}
				return json.Marshal(session.PromptResponse{Sent: "1", SettledBy: settled})
			}
			m.SetInboxVerbCaller(f.call, func() string { return "nonce" })
			show := func(it session.AttentionItem) {
				m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{other, it}})
			}
			show(first)
			m.OpenInboxOn(first.ID)
			m.renderInbox()
			run(t, m, m.InboxPeek())
			cmd := m.InboxAnswer(harness.ActionApprove, "")
			if cmd == nil {
				t.Fatal("Could not answer the first prompt")
			}
			if tc.eventFirst {
				show(next)
				m.CockpitSync()
			}
			if tc.moved && !m.cockpitSelectKey("i:"+other.ID) {
				t.Fatal("Could not select another agent")
			}
			fetch := m.applyInboxResponded(cmd().(InboxRespondedMsg))
			if tc.gap {
				m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{other}})
				m.renderInbox()
			}
			if !tc.eventFirst {
				show(next)
				fetch = m.InboxQuestionFetch()
			}
			m.CockpitSync()
			if tc.moved {
				if it, ok := m.inboxSelected(); !ok || it.ID != other.ID {
					t.Errorf("A late reply moved the cursor to %q", it.ID)
				}
				return
			}
			if tc.refused || tc.timeout {
				if it, ok := m.inboxSelected(); ok {
					t.Errorf("An unsuccessful answer selected %q", it.ID)
				}
				return
			}
			if it, ok := m.inboxSelected(); !ok || it.ID != next.ID {
				t.Fatalf("Selected %q after the answer, want %q\n%s", it.ID, next.ID, crewFrame(m))
			}
			if fetch == nil || fetch().(InboxQuestionPeekMsg).ItemID != next.ID {
				t.Fatal("The card did not read the next question")
			}
			next.ID = "d"
			show(next)
			m.CockpitSync()
			if it, ok := m.inboxSelected(); ok {
				t.Errorf("An unanswered question passed the selection to %q", it.ID)
			}
		})
	}
}
