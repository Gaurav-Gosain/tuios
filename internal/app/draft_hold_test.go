package app

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"github.com/charmbracelet/x/ansi"
)

func TestDraftHoldsMail(t *testing.T) {
	for _, width := range []int{80, 200} {
		m := inboxOS(t, zeroSettle())
		m.Width, m.Height = width, 24
		m.Windows = []*terminal.Window{{ID: "w-1", Workspace: 1, CustomName: "Astra", AgentState: "idle", AgentHarness: "codex", AgentQueued: 1, AgentDraftHeld: true}, {ID: "w-2", Workspace: 1, CustomName: "Tests", AgentState: "working", AgentHarness: "claude-code"}}
		it := item("1", session.AttentionNotice, "here", "w-1", session.DraftSummary(3), time.Now().UnixNano())
		it.CanKeepDraft = true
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

func TestDraftHoldOnlyTheKeyboard(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.Width, m.Height = 80, 24
	m.Windows = []*terminal.Window{{ID: "w-1", Workspace: 1, CustomName: "Astra", AgentState: "idle", AgentHarness: "codex", AgentQueued: 1, AgentDraftHeld: true}}
	it := item("1", session.AttentionNotice, "here", "w-1", session.DraftSummary(1), time.Now().UnixNano())
	it.Count, it.CanKeepDraft = 1, true
	m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{it}})
	m.OpenInbox("")
	calls := 0
	m.SetInboxVerbCaller(func(verb string, params map[string]any, _ time.Duration) (json.RawMessage, error) {
		if verb != "keep-draft" || params["human_nonce"] != "attached" || params["id"] != "1" {
			t.Fatal(verb, params)
		}
		calls++
		return nil, nil
	}, func() string { return "attached" })
	m.ProcessingRemoteKeys = true
	if cmd, _ := m.InboxKeepDraft(); cmd != nil {
		t.Fatal("an agent can press the key")
	}
	m.ProcessingRemoteKeys = false
	cmd, ok := m.InboxKeepDraft()
	if !ok || cmd == nil {
		t.Fatal("no action for the keyboard")
	}
	cmd()
	if calls != 1 {
		t.Fatal(calls)
	}
	m.CockpitKey(config.ActionInboxGo)
	if m.ShowInbox || m.GetFocusedWindow() == nil || m.GetFocusedWindow().ID != "w-1" || m.Mode != TerminalMode {
		t.Fatalf("after Enter: inbox=%v focus=%d mode=%v workspace=%d", m.ShowInbox, m.FocusedWindow, m.Mode, m.CurrentWorkspace)
	}
}
