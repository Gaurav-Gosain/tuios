package app

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestBoardNeverStoresReplacementUnderOriginalHash(t *testing.T) {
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
	a := session.TaskAttachment{Name: "log.txt", Kind: session.AttachText, Hash: "old"}
	ck.card = &ckTaskDetail{key: ckTaskKey(row), attachments: []session.TaskAttachment{a}}
	body := `{"attachment":{"name":"log.txt","kind":"text","hash":"new"},"content":"bmV3"}`
	m.Inbox.call = func(string, map[string]any, time.Duration) (json.RawMessage, error) {
		return json.RawMessage(body), nil
	}
	read := func() kbFileMsg {
		t.Helper()
		cmd := m.kbPreviewFileFetch()
		if cmd == nil {
			t.Fatal("Expected an attachment request.")
		}
		return cmd().(kbFileMsg)
	}
	m.applyKBFile(read())
	files := &ck.kb.pv.files
	if files.m[kbFileKey(a)] != nil || files.bytes != 0 || ck.card != nil {
		t.Fatal("The preview kept an outdated file or card.")
	}
	row.ID = "t2"
	m.applyBoardSnapshot(InboxSnapshotMsg{Cards: []session.TaskRow{row}})
	if !m.cockpitSelectKey("t:here/t2") {
		t.Fatal("Cannot select the second card.")
	}
	ck.card = &ckTaskDetail{key: ckTaskKey(row), attachments: []session.TaskAttachment{a}}
	body = `{"attachment":{"name":"log.txt","kind":"text","hash":"old"},"content":"b2xk"}`
	m.applyKBFile(read())
	if f := files.m[kbFileKey(a)]; f == nil || f.text != "old" || files.bytes != 3 {
		t.Fatalf("Expected the original file. Got %+v.", f)
	}
}
