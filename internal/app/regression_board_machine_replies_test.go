package app

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestBoardRepliesStayOnTheMachineThatTookTheAction(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.AttachedHost = "build"
	m.FocusedWindow = 0
	m.ShowInbox = true
	ck := &m.Inbox.ck
	ck.board = true
	row := session.TaskRow{Session: m.SessionName, ID: "t1", Title: "Build", Stage: session.TaskStageTodo}
	m.applyBoardSnapshot(InboxSnapshotMsg{Cards: []session.TaskRow{row}})
	if !m.cockpitSelectKey("t:here/t1") {
		t.Fatal("Cannot select the first card.")
	}
	m.SetInboxVerbCaller(func(verb string, _ map[string]any, _ time.Duration) (json.RawMessage, error) {
		result := row
		switch verb {
		case "claim-task":
			result.Holder = &session.TaskHolder{Window: "w-1"}
		case "set-task-stage":
			result.Stage = session.TaskStagePlan
		case "add-task":
			result.ID = "t2"
		default:
			t.Fatalf("Unexpected request %q.", verb)
		}
		return json.Marshal(result)
	}, func() string { return "test" })
	move, take := m.kanbanSetStage(row, session.TaskStagePlan), m.CockpitTake()
	m.kanbanNewCard()
	m.CockpitNewCardPaste("Second")
	add := m.kanbanAddSend()
	if move == nil || take == nil || add == nil {
		t.Fatal("Expected move, take and add requests.")
	}
	m.AttachedHost = ""
	home := row
	home.Title = "Home"
	m.applyBoardSnapshot(InboxSnapshotMsg{Cards: []session.TaskRow{home}})
	before := ck.key
	moved := move().(ckCardMsg)
	taken := take().(ckTakeMsg)
	added := add().(ckCardMsg)
	if moved.err != nil || moved.row.Stage != session.TaskStagePlan || taken.err != nil || taken.row.Holder == nil || added.err != nil || added.row.ID != "t2" {
		t.Fatal("Expected three successful replies from the first machine.")
	}
	m.applyCardReply(moved)
	m.applyTake(taken)
	m.applyCardReply(added)
	if ck.key != before || len(ck.cards) != 1 || ck.cards[0].Title != "Home" || ck.cards[0].Holder != nil || ck.cards[0].Stage != session.TaskStageTodo {
		t.Fatalf("The previous machine changed the current board. Got %+v.", ck.cards)
	}
	m.AttachedHost = "build"
	m.applyBoardSnapshot(InboxSnapshotMsg{Cards: []session.TaskRow{row}})
	m.applyCardReply(moved)
	if ck.cards[0].Stage != session.TaskStagePlan {
		t.Fatal("The board ignored a reply from the current machine.")
	}
}
