package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestNewCardStaysInOriginalColumnWhenAnotherCardMoves(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.ShowInbox = true
	ck := &m.Inbox.ck
	ck.board = true
	row := session.TaskRow{Session: "here", ID: "t1", Stage: session.TaskStageTodo, Title: "First"}
	m.applyBoardSnapshot(InboxSnapshotMsg{Cards: []session.TaskRow{row}})
	if !m.cockpitSelectKey("t:here/t1") {
		t.Fatal("Cannot select the card.")
	}
	m.kanbanNewCard()
	m.CockpitNewCardPaste("NewTitle")
	row.Stage = session.TaskStagePlan
	m.applyTaskEvent(session.TaskActionStaged, row)
	if _, selected, ok := m.cockpitCard(); !ok || selected.Stage != row.Stage {
		t.Fatal("Expected the selected card to move to Plan.")
	}
	l := m.cockpitLook()
	c := ck.canvas.reset(120, 24, l.canvas)
	m.drawKanban(c, l, 0, 24, 0, 120)
	for _, col := range ck.kb.cols {
		text, _ := canvasRowText(c.tab, c.buf.Row(2)[col.x0:col.x1])
		if strings.Contains(text, "New card") {
			if session.TaskStages[col.g] != session.TaskStageTodo || ck.kb.add.stage != session.TaskStageTodo {
				t.Fatalf("Expected the editor and its destination in Todo. Got column %d and stage %s.", col.g, ck.kb.add.stage)
			}
			return
		}
	}
	t.Fatal("No column shows the editor.")
}
