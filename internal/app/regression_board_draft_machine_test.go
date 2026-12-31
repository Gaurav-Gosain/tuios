package app

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestNewCardCannotFollowSessionNameToAnotherMachine(t *testing.T) {
	for _, tc := range []struct{ from, to string }{{"", "build"}, {"build", ""}} {
		m := inboxOS(t, zeroSettle())
		m.AttachedHost = tc.from
		m.ShowInbox = true
		ck := &m.Inbox.ck
		ck.board = true
		row := session.TaskRow{Session: "here", ID: "t1", Stage: session.TaskStageTodo, Title: "First"}
		m.applyBoardSnapshot(InboxSnapshotMsg{Cards: []session.TaskRow{row}})
		if !m.cockpitSelectKey("t:here/t1") {
			t.Fatal("Cannot select the card.")
		}
		var title string
		m.SetInboxVerbCaller(func(verb string, params map[string]any, _ time.Duration) (json.RawMessage, error) {
			if verb != "add-task" || params["session"] != "here" {
				t.Fatalf("Unexpected request %q for %v.", verb, params["session"])
			}
			title, _ = params["title"].(string)
			return json.RawMessage("{}"), nil
		}, func() string { return "test" })
		m.kanbanNewCard()
		m.CockpitNewCardPaste("Local draft")
		m.AttachedHost = tc.to
		if m.kanbanAddSend() != nil {
			t.Fatal("The new machine received a request for the previous machine.")
		}
		if !m.CockpitNewCardOpen() || ck.kb.add.ed.Text() != "Local draft" {
			t.Fatal("The switch lost the draft.")
		}
		m.AttachedHost = tc.from
		cmd := m.kanbanAddSend()
		if cmd == nil {
			t.Fatal("Cannot submit the draft on the original machine.")
		}
		cmd()
		if title != "Local draft" {
			t.Fatalf("Expected the original title. Got %q.", title)
		}
	}
}
