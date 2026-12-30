package app

import (
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"github.com/charmbracelet/x/ansi"
)

func TestQuietResultAndWaitingAgent(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.Width, m.Height = 80, 24
	at := time.Now().Add(-2 * time.Minute).UnixNano()
	m.Windows = []*terminal.Window{
		{ID: "w1", Workspace: 1, CustomName: "Review", AgentHarness: "codex", AgentState: "done", AgentStateAt: at},
		{ID: "w2", Workspace: 1, CustomName: "Build", AgentHarness: "codex", AgentState: "idle", AgentStateAt: at, AgentWaitsOn: "for mail"},
	}
	m.Settings.SidebarDoneHold = 0
	m.markFocusedAgentSeen(0)
	m.applyInboxSnapshot(InboxSnapshotMsg{})
	m.OpenInbox("")
	view := inboxText(m)
	if !strings.Contains(view, "Done") || !strings.Contains(view, "Waits for mail") || m.Inbox.ck.groupN[ckNeeds]+m.Inbox.ck.groupN[ckReview] != 0 {
		t.Error(view)
	}
	for i, w := range m.Windows {
		e := sidebarAgentEntry{State: w.AgentState, DoneSeen: i == 0, WaitsOn: w.AgentWaitsOn, Title: w.CustomName, Harness: w.AgentHarness, StateAt: at}
		row, _ := m.sidebarAgentRow(e, sidebarVariantFull, 23, theme.UIPtr(), sidebarRowState{}, false, false)
		if !strings.Contains(ansi.Strip(row), []string{"Done", "Waiting"}[i]) || ansi.StringWidth(row) > 23 {
			t.Error(ansi.Strip(row))
		}
	}
}
