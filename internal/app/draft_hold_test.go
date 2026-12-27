package app

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"github.com/charmbracelet/x/ansi"
)

func TestDraftHoldsMail(t *testing.T) {
	for _, width := range []int{80, 200} {
		m := inboxOS(t, zeroSettle())
		m.Width, m.Height = width, 24
		m.Windows = []*terminal.Window{{ID: "w-1", CustomName: "Astra", AgentState: "idle", AgentHarness: "codex", AgentQueued: 1, AgentDraftHeld: true}, {ID: "w-2", CustomName: "Tests", AgentState: "working", AgentHarness: "claude-code"}}
		it := item("1", session.AttentionNotice, "here", "w-1", session.DraftSummary(3), time.Now().UnixNano())
		it.Name, it.Harness, it.Count = "Astra", "codex", 3
		m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{it}})
		m.OpenInbox("")
		frame, _, _ := m.renderInbox()
		e := sidebarAgentEntry{SessionID: "here", WindowID: "w-1", Title: "Astra", State: "idle", Harness: "codex", DraftHeld: true, Queued: 1}
		rail, _ := m.sidebarAgentRow(e, sidebarVariantFull, 27, theme.UIPtr(), sidebarRowState{}, false, false)
		if dir := os.Getenv("DRAFT_FRAMES"); dir != "" {
			if err := os.WriteFile(fmt.Sprintf("%s/%d.ansi", dir, width), []byte(rail+"\n\n"+frame), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if !strings.Contains(ansi.Strip(rail), "3") || !strings.Contains(ansi.Strip(rail), "text") || !strings.Contains(ansi.Strip(frame), "3 messages") {
			t.Errorf("%d: %s\n%s", width, ansi.Strip(rail), ansi.Strip(frame))
		}
	}
}
