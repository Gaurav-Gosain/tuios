package app

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestBoardDropsOnlyInVisibleColumns(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.ShowInbox = true
	ck := &m.Inbox.ck
	ck.board = true
	row := session.TaskRow{Session: "here", ID: "t1", Stage: session.TaskStageTodo, Title: "First"}
	m.applyBoardSnapshot(InboxSnapshotMsg{Cards: []session.TaskRow{row}})
	if !m.cockpitSelectKey("t:here/t1") {
		t.Fatal("Cannot select the card.")
	}
	m.SetInboxVerbCaller(func(string, map[string]any, time.Duration) (json.RawMessage, error) {
		return json.RawMessage("{}"), nil
	}, func() string { return "test" })
	l := m.cockpitLook()
	c := ck.canvas.reset(120, 28, l.canvas)
	m.drawKanban(c, l, 3, 26, 1, 120)
	target := -1
	for _, col := range ck.kb.cols {
		if session.TaskStages[col.g] == session.TaskStagePlan {
			target = col.x0 + 1
		}
	}
	if target < 0 {
		t.Fatal("The Plan column is missing.")
	}
	for _, tc := range []struct {
		y, width int
		want     bool
	}{{3, 120, false}, {27, 120, false}, {10, 120, true}, {10, 75, false}} {
		m.kanbanPress(ckHit{key: "t:here/t1"}, 4, 8)
		if !m.kanbanDragTo(target, tc.y) {
			t.Fatal("The drag did not start.")
		}
		m.Width = tc.width
		cmd, taken := m.CockpitRelease(target, tc.y)
		if !taken || (cmd != nil) != tc.want || ck.kb.drag != nil {
			t.Fatalf("Unexpected drop at row %d and width %d.", tc.y, tc.width)
		}
	}
}
