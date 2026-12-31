package app

import (
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestBoardClickRevealsAttachmentAfterLongBodyCloses(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.ShowInbox = true
	ck := &m.Inbox.ck
	ck.board = true
	row := session.TaskRow{Session: "here", ID: "t1", Stage: session.TaskStageTodo, Title: "Notes", AttachmentCount: 2}
	m.applyBoardSnapshot(InboxSnapshotMsg{Cards: []session.TaskRow{row}})
	if !m.cockpitSelectKey("t:here/t1") {
		t.Fatal("Cannot select the card.")
	}
	ck.kb.pv.open = true
	m.Width = 180
	a := session.TaskAttachment{Name: "first.txt", Kind: session.AttachText, Hash: "first"}
	b := session.TaskAttachment{Name: "second.txt", Kind: session.AttachText, Hash: "second"}
	ck.card = &ckTaskDetail{key: ckTaskKey(row), attachments: []session.TaskAttachment{a, b}}
	pv := &ck.kb.pv
	pv.files.m = map[string]*kbFile{
		kbFileKey(a): {text: strings.Repeat("first\n", 80)},
		kbFileKey(b): {text: strings.Repeat("second\n", 80)},
	}
	l := m.cockpitLook()
	draw := func() {
		ck.hits = nil
		c := ck.canvas.reset(180, 24, l.canvas)
		m.drawKanbanPreview(c, l, 100, 80, 0, 24, 0, false, time.Now())
	}
	draw()
	m.kbPreviewScroll(pv.lines)
	draw()
	if pv.scroll == 0 {
		t.Fatal("Expected the first attachment to fill the preview.")
	}
	for _, h := range ck.hits {
		if h.action == "pv-att:1" {
			m.CockpitClick(h.x0+25, h.y0)
			break
		}
	}
	draw()
	if pv.att != 1 || len(pv.attAt) != 2 {
		t.Fatal("The click did not select the second attachment.")
	}
	if y := pv.attAt[1] - pv.scroll; y < 0 || y >= pv.rows {
		t.Fatalf("The selected row is outside the preview at row %d.", y)
	}
}
