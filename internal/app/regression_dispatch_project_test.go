package app

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestDispatchKeepsOnlyCurrentBoard(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.AttachedHost = "build"
	m.FocusedWindow = 0
	m.OpenInbox("")
	ck := &m.Inbox.ck
	ck.board = true
	m.SetInboxVerbCaller(func(verb string, params map[string]any, _ time.Duration) (json.RawMessage, error) {
		project := "first"
		if verb == "get-task-dispatch" {
			switch params["window"] {
			case m.Windows[0].ID:
			case m.Windows[1].ID:
				project = "second"
			default:
				t.Fatalf("The request has no known pane. Got %v.", params)
			}
		}
		return json.Marshal(session.DispatchStatus{Board: &session.DispatchBoardRow{Board: project, Project: project, Mode: session.DispatchPull}})
	}, nil)
	old := m.cockpitDispatchCmd()().(ckDispatchMsg)
	m.applyDispatch(old)
	if ck.dispatchBoard != "first" {
		t.Fatal("The first board did not load.")
	}
	late := m.setDispatch(map[string]any{"action": "mode", "project": "first"}, "")().(ckDispatchMsg)
	m.CloseInbox()
	m.FocusedWindow = 1
	m.OpenInbox("")
	if ck.dispatch != nil || ck.dispatchBoard != "" {
		t.Error("The previous board is still active during the read.")
	}
	next := m.CockpitSideWanted()
	if next == nil {
		t.Fatal("Reopening the board did not request dispatch settings.")
	}
	if m.CockpitSideWanted() != nil {
		t.Fatal("The board requested the same settings twice.")
	}
	m.applyDispatch(next().(ckDispatchMsg))
	m.applyDispatch(late)
	m.applyDispatch(old)
	if ck.dispatchBoard != "second" || ck.dispatch == nil || ck.dispatch.Board == nil || ck.dispatch.Board.Project != "second" {
		t.Fatal("A late reply selected the first project.")
	}
}
