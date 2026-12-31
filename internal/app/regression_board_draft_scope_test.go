package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestNewCardNeedsAVisibleBoard(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.ShowInbox = true
	m.Inbox.ck.board = true
	m.Inbox.Select = "host:build"
	if m.kanbanDrawable() {
		t.Fatal("Expected the linked machine filter to hide the board.")
	}
	m.CockpitKey(config.ActionInboxNewAgent)
	if m.CockpitNewCardOpen() {
		t.Fatal("The hidden board opened a local editor.")
	}
	m.Inbox.Select = ""
	m.CockpitKey(config.ActionInboxNewAgent)
	if !m.CockpitNewCardOpen() {
		t.Fatal("The visible board did not open the editor.")
	}
}
