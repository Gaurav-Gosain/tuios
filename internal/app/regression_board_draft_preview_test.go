package app

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestNewCardIsVisibleWithZoomedPreview(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.ShowInbox = true
	ck := &m.Inbox.ck
	ck.board = true
	row := session.TaskRow{Session: "here", ID: "t1", Stage: session.TaskStageTodo, Title: "First"}
	m.applyBoardSnapshot(InboxSnapshotMsg{Cards: []session.TaskRow{row}})
	if !m.cockpitSelectKey("t:here/t1") {
		t.Fatal("Cannot select the card.")
	}
	ck.kb.pv.open, ck.kb.pv.zoom = true, true
	if !m.kbPreviewShown() {
		t.Fatal("Expected an open card preview.")
	}
	if _, handled := m.CockpitKey(config.ActionInboxNewAgent); !handled || !m.CockpitNewCardOpen() {
		t.Fatal("The board did not open the editor.")
	}
	m.CockpitNewCardPaste("FreshTitle")
	frame, _, _, _ := m.renderCockpit()
	if !strings.Contains(ansi.Strip(frame), "FreshTitle") {
		t.Fatal("The preview covers the new title.")
	}
	if !ck.kb.pv.open || !ck.kb.pv.zoom {
		t.Fatal("Editing the title discarded the preview settings.")
	}
}
