package app

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestCardReplacementReloadsDetailsAndRejectsOldReply(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.ShowInbox = true
	ck := &m.Inbox.ck
	ck.board = true
	row := session.TaskRow{Session: "here", ID: "t1", Stage: session.TaskStageTodo, AttachmentCount: 1}
	m.applyBoardSnapshot(InboxSnapshotMsg{Cards: []session.TaskRow{row}})
	if !m.cockpitSelectKey("t:here/t1") {
		t.Fatal("Cannot select the card.")
	}
	ck.kb.pv.open = true
	body := `{"attachments":[{"name":"test.txt","hash":"old"}]}`
	m.Inbox.call = func(string, map[string]any, time.Duration) (json.RawMessage, error) {
		return json.RawMessage(body), nil
	}
	read := func() ckTaskMsg {
		t.Helper()
		cmd := m.cockpitCardFetch()
		if cmd == nil {
			t.Fatal("Expected a request for card details.")
		}
		return cmd().(ckTaskMsg)
	}
	m.applyCard(read())
	other := row
	other.ID = "t2"
	m.applyTaskEvent(session.TaskActionAttached, other)
	if m.cockpitCardFetch() != nil {
		t.Fatal("An event for another card caused a reload.")
	}
	m.applyTaskEvent(session.TaskActionAttached, row)
	body = `{"attachments":[{"name":"test.txt","hash":"second"}]}`
	delayed := read()
	m.applyTaskEvent(session.TaskActionAttached, row)
	body = `{"attachments":[{"name":"test.txt","hash":"third"}]}`
	m.applyCard(read())
	m.applyCard(delayed)
	if a, ok := m.kbPreviewSelected(); !ok || a.Hash != "third" {
		t.Fatalf("Expected the latest attachment. Got %+v.", a)
	}
}
