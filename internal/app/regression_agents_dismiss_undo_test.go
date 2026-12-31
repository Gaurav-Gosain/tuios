package app

import (
	"encoding/json"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestAgentsRememberEachDismissedResume(t *testing.T) {
	for _, marked := range []bool{false, true} {
		m := endedList(t, 146)
		a := m.Inbox.Items[m.inboxIndex("2")]
		b := m.Inbox.Items[m.inboxIndex("3")]
		a.LeadRun, b.LeadRun = "", ""
		m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{a, b}})
		restored := map[string]int{}
		m.SetInboxVerbCaller(func(verb string, p map[string]any, _ time.Duration) (json.RawMessage, error) {
			id := p["id"].(string)
			if verb == "mark-attention" && p["action"] == "restore" {
				restored[id]++
			} else if verb != "dismiss-attention" {
				t.Fatalf("Unexpected request %s.", verb)
			}
			return json.Marshal(map[string]string{"id": id})
		}, func() string { return "nonce-1" })
		if !m.cockpitSelectKey("b:shared") {
			t.Fatal("The two offers did not form a group.")
		}
		m.rememberInboxUndo("previous", "Earlier")
		var cmd tea.Cmd
		if marked {
			m.InboxAgentsToggleMark()
			cmd = m.InboxAgentsBulkDismiss()
		} else {
			cmd = m.InboxDismiss()
		}
		if cmd == nil {
			t.Fatal("The group did not dismiss.")
		}
		actions, ok := cmd().(tea.BatchMsg)
		if !ok || len(actions) != 2 {
			t.Fatal("Expected two dismiss requests.")
		}
		for _, act := range actions {
			m.applyInboxDismissed(act().(InboxDismissedMsg))
		}
		for range 2 {
			undo, ok := m.InboxUndo()
			if !ok || undo == nil {
				t.Fatalf("Undo skipped a dismissed offer. Marks enabled = %t.", marked)
			}
			undo()
		}
		if restored[a.ID] != 1 || restored[b.ID] != 1 || len(restored) != 2 {
			t.Fatalf("Undo restored the wrong offers. Got %v.", restored)
		}
	}
}
