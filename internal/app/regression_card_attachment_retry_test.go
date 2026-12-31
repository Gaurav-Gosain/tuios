package app

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestBoardReopensFailedPreviewWithoutDroppingGoodFiles(t *testing.T) {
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
	a := session.TaskAttachment{Name: "log.txt", Kind: session.AttachText, Hash: "log"}
	ck.card = &ckTaskDetail{key: ckTaskKey(row), attachments: []session.TaskAttachment{a}}
	files := &ck.kb.pv.files
	files.m = map[string]*kbFile{"good": {text: "good", size: 4}}
	files.bytes = 4
	m.Inbox.call = func(string, map[string]any, time.Duration) (json.RawMessage, error) {
		return nil, errors.New("timeout")
	}
	cmd := m.kbPreviewFileFetch()
	if cmd == nil {
		t.Fatal("Expected the first file request.")
	}
	m.applyKBFile(cmd().(kbFileMsg))
	if m.kbPreviewFileFetch() != nil {
		t.Fatal("A redraw repeated the failed request.")
	}
	m.kanbanPreviewClose()
	m.kanbanPreviewToggle()
	if m.kbPreviewFileFetch() == nil {
		t.Fatal("Reopening the preview did not retry the file.")
	}
	if files.m["good"] == nil || files.bytes != 4 {
		t.Fatal("Reopening the preview dropped a readable file.")
	}
	ck.card = &ckTaskDetail{key: ckTaskKey(row), err: "timeout"}
	m.kanbanPreviewClose()
	if m.kanbanPreviewToggle() == nil {
		t.Fatal("Reopening the preview did not retry the card.")
	}
}
