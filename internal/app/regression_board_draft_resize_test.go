package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestBoardKeepsNewCardVisibleBelowColumnWidth(t *testing.T) {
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
	m.CockpitNewCardPaste("VisibleTitle")
	for _, width := range []int{100, 79, 64, 100} {
		m.Width = width
		frame, _, _, _ := m.renderCockpit()
		if !strings.Contains(ansi.Strip(frame), "VisibleTitle") {
			t.Fatalf("The draft is hidden at width %d.", width)
		}
	}
	m.Width = 70
	m.CockpitNewCardKey(tea.KeyPressMsg{Code: tea.KeyEscape})
	frame, _, _, _ := m.renderCockpit()
	if m.CockpitNewCardOpen() || strings.Contains(ansi.Strip(frame), "VisibleTitle") {
		t.Fatal("Esc did not close the draft.")
	}
}
