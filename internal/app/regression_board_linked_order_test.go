package app

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestLatestLinkedBoardSurvivesDelayedReplies(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.Inbox.ck.board = true
	m.applyBoardSnapshot(InboxSnapshotMsg{Cards: []session.TaskRow{{ID: "t1", Session: "here"}}})
	read := func(title string) ckFarCardsMsg {
		t.Helper()
		m.Inbox.call = func(string, map[string]any, time.Duration) (json.RawMessage, error) {
			if title == "" {
				return nil, errors.New("timeout")
			}
			return json.Marshal(map[string]any{"tasks": []session.TaskRow{
				{ID: "t2", Session: "work", Host: "build", Title: title},
			}})
		}
		cmd := m.cockpitFarCardsCmd()
		if cmd == nil {
			t.Fatal("Expected a request for linked cards.")
		}
		return cmd().(ckFarCardsMsg)
	}
	first, failed, latest := read("First"), read(""), read("Latest")
	for _, reply := range []ckFarCardsMsg{latest, first, failed} {
		m.applyFarCards(reply)
		cards := m.Inbox.ck.cards
		if len(cards) != 2 || cards[0].ID != "t1" || cards[1].Title != "Latest" {
			t.Fatalf("Expected the local card and the latest linked card. Got %+v.", cards)
		}
	}
}
