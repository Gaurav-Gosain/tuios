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
	for _, tc := range []struct {
		name, summary, rail, compact string
		count                        int
		draft                        bool
	}{
		{"draft", session.DraftSummary(3), "Draft holds 3", "Draft (3)", 3, true},
		{"small", session.SmallPaneSummary(2), "Enlarge for 2", "Resize (2)", 2, false},
	} {
		for _, width := range []int{80, 200} {
			m := inboxOS(t, zeroSettle())
			m.Width, m.Height = width, 24
			m.Windows = []*terminal.Window{{ID: "w-1", Workspace: 1, CustomName: "Astra", AgentState: "idle", AgentHarness: "codex", AgentQueued: 1, AgentDraftHeld: tc.draft}, {ID: "w-2", Workspace: 1, CustomName: "Tests", AgentState: "working", AgentHarness: "claude-code"}}
			it := item("1", session.AttentionNotice, "here", "w-1", tc.summary, time.Now().UnixNano())
			it.CanKeepDraft = tc.draft
			it.Name, it.Harness, it.Count = "Astra", "codex", tc.count
			m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{it}})
			m.OpenInbox("")
			frame, _, _ := m.renderInbox()
			e := sidebarAgentEntry{SessionID: "here", WindowID: "w-1", Title: "Astra", State: "idle", Harness: "codex", DraftHeld: tc.draft, Queued: 1}
			rail, _ := m.sidebarAgentRow(e, sidebarVariantFull, 27, theme.UIPtr(), sidebarRowState{}, false, false)
			if dir := os.Getenv("DRAFT_FRAMES"); dir != "" {
				if err := os.WriteFile(fmt.Sprintf("%s/%s-%d.ansi", dir, tc.name, width), []byte(rail+"\n\n"+frame), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if got := deliveryLabel(it, 12); got != tc.compact {
				t.Errorf("compact delivery label: %q", got)
			}
			if got := deliveryLabel(it, 8); got != fmt.Sprintf("%d held", tc.count) {
				t.Errorf("short delivery label: %q", got)
			}
			row, view := ansi.Strip(rail), ansi.Strip(frame)
			narrow, _ := m.sidebarAgentRow(e, sidebarVariantFull, 23, theme.UIPtr(), sidebarRowState{}, false, false)
			if !strings.Contains(ansi.Strip(narrow), tc.rail) || ansi.StringWidth(narrow) > 23 {
				t.Errorf("narrow rail: %q", ansi.Strip(narrow))
			}
			if !strings.Contains(row, tc.rail) || ansi.StringWidth(rail) > 27 ||
				!strings.Contains(view, "open pane") || strings.Contains(view, "keep text and deliver") != tc.draft ||
				!strings.Contains(view, tc.summary) && !strings.Contains(view, tc.rail) {
				t.Errorf("%d: %s\n%s", width, row, view)
			}
			m.CockpitKey(config.ActionInboxGo)
			if m.ShowInbox || m.GetFocusedWindow() == nil || m.GetFocusedWindow().ID != "w-1" || m.Mode != TerminalMode {
				t.Errorf("%s: Enter did not focus the pane", tc.name)
			}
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

func TestDraftHoldBeforeNotice(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.Width, m.Height = 120, 40
	m.Windows = []*terminal.Window{{ID: "w-1", Workspace: 1, CustomName: "Astra", AgentState: "idle", AgentHarness: "codex", AgentQueued: 1, AgentDraftHeld: true}}
	m.applyInboxSnapshot(InboxSnapshotMsg{})
	m.OpenInbox("")
	frame, _, _ := m.renderInbox()
	view := ansi.Strip(frame)
	if !strings.Contains(view, "Waits:") || !strings.Contains(view, session.DraftHeldSummary) {
		t.Fatalf("the idle row hides the draft before the notice appears\n%s", view)
	}
}
