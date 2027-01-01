//go:build linux || darwin

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/agents"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
)

func TestStage6PartAUnifiedAgentStateEveryState(t *testing.T) {
	hubSock, _, fakeHome := startStageDaemons(t)
	workDir := filepath.Join(fakeHome, "state-sync")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}
	hubVC := dialVC(t, hubSock)
	if _, err := hubVC.Call("new-session", map[string]any{"name": "state-sync", "cwd": workDir}); err != nil {
		t.Fatalf("new-session: %v", err)
	}

	winNeeds := newDaemonWindow(t, hubVC, "state-sync", "agent-needs", workDir, "sleep 60", 1)
	winWork := newDaemonWindow(t, hubVC, "state-sync", "agent-work", workDir, "sleep 60", 1)
	winFail := newDaemonWindow(t, hubVC, "state-sync", "agent-fail", workDir, "sleep 60", 1)
	winDone := newDaemonWindow(t, hubVC, "state-sync", "agent-done", workDir, "sleep 60", 1)
	winIdle := newDaemonWindow(t, hubVC, "state-sync", "agent-idle", workDir, "sleep 60", 1)

	setState := func(win, state, msg string) {
		t.Helper()
		if _, err := hubVC.Call("set-agent-state", map[string]any{
			"session": "state-sync",
			"window":  win,
			"harness": "claude",
			"state":   state,
			"message": msg,
		}); err != nil {
			t.Fatalf("set-agent-state %s=%s: %v", win, state, err)
		}
	}
	setState(winNeeds, "working", "Checking TTL")
	setState(winWork, "working", "Compiling shaders")
	setState(winFail, "errored", "Migration checksum mismatch")
	setState(winDone, "done", "Finished schema review")
	setState(winIdle, "idle", "")

	go func() {
		vc := dialVC(t, hubSock)
		_, _ = vc.Call("ask-human", map[string]any{
			"session":  "state-sync",
			"window":   winNeeds,
			"question": "Use 30m TTL?",
			"options":  []string{"Yes", "No"},
			"timeout":  15000,
		})
	}()

	a, tt, _ := startAppForStage3(t, hubSock, true)
	stageWaitUntil(t, tt, 8*time.Second, "all five agents and their panes", func() bool {
		a.ag.RefreshNow()
		for _, id := range []string{winNeeds, winWork, winFail, winDone, winIdle} {
			if a.st.Pane(id) == nil {
				return false
			}
		}
		lbl, st, ok := a.ag.PaneState("", winNeeds)
		return len(a.ag.Rows.Peek()) >= 5 && ok && lbl == "Needs you" && st == proto.Waiting
	})

	cases := []struct {
		win        string
		wantLabel  string
		wantStatus proto.Status
	}{
		{winNeeds, "Needs you", proto.Waiting},
		{winWork, "Working", proto.Working},
		{winFail, "Failed", proto.Failed},
		{winDone, "Done", proto.Idle},
		{winIdle, "Quiet", proto.Idle},
	}
	for _, tc := range cases {
		row, ok := a.ag.RowForPane("", tc.win)
		if !ok {
			t.Fatalf("missing agent row for %s", tc.win)
		}
		rowLbl, rowSt := agents.RowState(row)
		if rowLbl != tc.wantLabel || rowSt != tc.wantStatus {
			t.Errorf("RowState(%s) = (%q, %v), want (%q, %v)", tc.win, rowLbl, rowSt, tc.wantLabel, tc.wantStatus)
		}
		paneLbl, paneSt, ok := a.ag.PaneState("", tc.win)
		if !ok || paneLbl != rowLbl || paneSt != rowSt {
			t.Errorf("PaneState(%s) = (%q, %v, %v), want (%q, %v, true)", tc.win, paneLbl, paneSt, ok, rowLbl, rowSt)
		}
		if got := a.st.PaneStatus(tc.win); got != rowSt {
			t.Errorf("store.PaneStatus(%s) = %v, want %v (must match agents.RowState)", tc.win, got, rowSt)
		}
	}

	a.openMode("agents")
	a.ag.OpenViewMode("board")
	tt.Frame()
	if !tt.HasText("Needs you") || !tt.HasText("Working") || !tt.HasText("Done") || !tt.HasText("Failed") {
		t.Fatalf("expected unified states visible across sidebar, list, and board; texts: %q", tt.Texts())
	}
}

func TestStage6PartAMailTitleAndTabWidthSetting(t *testing.T) {
	def := settings.Default()
	if def.TabWidth != 4 {
		t.Fatalf("expected default TabWidth 4, got %d", def.TabWidth)
	}

	hubSock, _, fakeHome := startStageDaemons(t)
	workDir := filepath.Join(fakeHome, "mail-title")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}
	hubVC := dialVC(t, hubSock)
	if _, err := hubVC.Call("new-session", map[string]any{"name": "mail-title", "cwd": workDir}); err != nil {
		t.Fatalf("new-session: %v", err)
	}
	winID := newDaemonWindow(t, hubVC, "mail-title", "bot", workDir, "sleep 60", 1)
	_, _ = hubVC.Call("set-agent-state", map[string]any{
		"session": "mail-title", "window": winID, "harness": "claude", "state": "working", "message": "Sending report",
	})
	_, _ = hubVC.Call("send-agent-message", map[string]any{
		"session": "mail-title", "to": "human", "from": winID, "subject": "Report ready", "text": "Summary attached.",
	})

	a, tt, _ := startAppForStage3(t, hubSock, true)
	stageWaitUntil(t, tt, 6*time.Second, "agent loaded", func() bool {
		a.ag.RefreshNow()
		return len(a.ag.Rows.Peek()) > 0
	})
	a.openMode("agents")
	a.ag.OpenViewMode("mail")
	stageWaitUntil(t, tt, 5*time.Second, "mail loaded", func() bool {
		return len(a.ag.MailItems.Peek()) > 0
	})
	tt.Frame()
	if !tt.HasText("Mail") {
		t.Fatalf("expected Mail heading, texts: %q", tt.Texts())
	}
	for _, txt := range tt.Texts() {
		if strings.EqualFold(txt, "Human mail") {
			t.Fatalf("unexpected legacy heading %q in mail view", txt)
		}
	}
}
