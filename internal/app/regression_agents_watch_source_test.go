package app

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestInboxIgnoresQueuedSnapshotFromPreviousWatch(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	next := func(title string) inboxWatchMsg {
		ch := make(chan tea.Msg, 1)
		m.inboxEvents = ch
		ch <- inboxCardsMsg{InboxSnapshotMsg{Cards: []session.TaskRow{
			{Session: "work", ID: "t1", Title: title, Stage: session.TaskStageTodo},
		}}}
		return listenForInbox(ch)().(inboxWatchMsg)
	}
	old := next("Old machine")
	m.AttachedHost = "build"
	current := next("New machine")
	m.handleInboxWatch(current)
	if m.handleInboxWatch(old) != nil {
		t.Fatal("The old watch started another reader.")
	}
	if cards := m.Inbox.ck.cards; len(cards) != 1 || cards[0].Title != "New machine" {
		t.Fatalf("Expected the new machine's card. Got %+v.", cards)
	}
}
