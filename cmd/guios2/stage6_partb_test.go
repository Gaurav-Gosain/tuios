//go:build linux || darwin

package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/internal/childproc"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/review"
)

func TestStage6PartBAllWeeklyAndRareActionsWiredAndWork(t *testing.T) {
	hubSock, _, fakeHome := startStageDaemons(t)
	workDir := filepath.Join(fakeHome, "partb-demo")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := childproc.Git(t.Context(), workDir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("initialize the test repository: %v\n%s", err, out)
	}
	hubVC := dialVC(t, hubSock)
	if _, err := hubVC.Call("new-session", map[string]any{"name": "partb-demo", "cwd": workDir}); err != nil {
		t.Fatalf("new-session: %v", err)
	}
	w1 := newDaemonWindow(t, hubVC, "partb-demo", "agent-a", workDir, "sleep 60", 1)
	w2 := newDaemonWindow(t, hubVC, "partb-demo", "agent-b", workDir, "sleep 60", 1)
	_, _ = hubVC.Call("set-agent-state", map[string]any{"session": "partb-demo", "window": w1, "harness": "claude", "state": "working", "message": "Checking diffs"})
	_, _ = hubVC.Call("set-agent-state", map[string]any{"session": "partb-demo", "window": w2, "harness": "codex", "state": "done", "message": "Completed build"})

	go func() {
		vc := dialVC(t, hubSock)
		_, _ = vc.Call("ask-human", map[string]any{
			"session": "partb-demo", "window": w1, "question": "Proceed?", "options": []string{"Yes", "No"}, "timeout": 15000,
		})
	}()

	a, tt, _ := startAppForStage3(t, hubSock, true)
	stageWaitUntil(t, tt, 8*time.Second, "two panes and two agents loaded", func() bool {
		a.ag.RefreshNow()
		ss := a.st.Session(a.st.Selected.Peek())
		return ss != nil && len(ss.Panes.Peek()) >= 2 && a.ag.NeedsCount.Peek() >= 1 && len(a.ag.Rows.Peek()) >= 2
	})

	required := []string{
		"gui_split_root_right", "gui_split_root_down",
		"swap_left", "swap_right", "swap_up", "swap_down",
		"gui_resize_left", "gui_resize_right", "gui_resize_up", "gui_resize_down",
		"gui_reopen_closed", "gui_switcher", "gui_switcher_back",
		"gui_pane_picker", "choose_tree", "all_windows",
		"prefix_rename_window", "window_prefix_rename", "workspace_prefix_rename",
		"send_to_workspace_1", "send_to_workspace_2", "send_to_workspace_9",
		"pane.browser", "browser.address",
		"session.attention", "prefix_next_attention", "prefix_jump_notif",
		"next_agent", "prev_agent", "prefix_next_finished", "prefix_last_message",
		"prefix_explore", "prefix_file_search", "project.open",
		"review_next_hunk", "review_prev_hunk", "review_undo_stage",
		"next_host", "prev_host",
		"pane.stack.with", "pane.stack.next", "pane.stack.previous", "pane.unstack",
		"session.space", "space.rename",
		"session.color", "set_session_accent", "pane.color", "set_accent",
		"machine.forwards", "prefix_transfers",
		"inbox_mark", "inbox_sort",
		"screenshot_window", "prefix_screenshot",
	}
	for _, id := range required {
		if !a.ch.reg.Runs(actions.Entry{ID: id}) && !a.router.Handles(id) {
			t.Errorf("Part B action %q is not wired in registry or router", id)
		}
	}

	a.ch.reg.Run(actions.Entry{ID: "session.attention"})
	tt.Frame()
	if a.mode.Peek() != "agents" {
		t.Fatalf("expected session.attention to open agents mode, got %q", a.mode.Peek())
	}
	if row, ok := a.ag.SelectedRow(); !ok || row.Window != w1 {
		t.Fatalf("expected session.attention to select waiting agent %s, got %+v", w1, row)
	}

	a.ch.reg.Run(actions.Entry{ID: "prefix_next_finished"})
	tt.Frame()
	if row, ok := a.ag.SelectedRow(); !ok || row.Window != w2 {
		t.Fatalf("expected prefix_next_finished to select done agent %s, got %+v", w2, row)
	}

	a.ch.reg.Run(actions.Entry{ID: "prev_agent"})
	tt.Frame()
	if row, ok := a.ag.SelectedRow(); !ok || row.Window != w1 {
		t.Fatalf("expected prev_agent to select %s, got %+v", w1, row)
	}

	a.ch.reg.Run(actions.Entry{ID: "prefix_explore"})
	tt.Frame()
	if a.mode.Peek() != "files" {
		t.Fatalf("expected prefix_explore to open files mode, got %q", a.mode.Peek())
	}

	a.ch.reg.Run(actions.Entry{ID: "gui_pane_picker"})
	tt.Frame()
	if a.router.Menu.Peek() != "labels" {
		t.Fatalf("expected gui_pane_picker to arm labels menu, got %q", a.router.Menu.Peek())
	}
	a.router.Cancel()

	a.openMode("review")
	rs := a.Review()
	stageWaitUntil(t, tt, 4*time.Second, "initial review load settled", func() bool {
		return !rs.Loading.Peek()
	})
	rs.Diff.Set(&review.Diff{
		Files: []review.File{{
			Path: "cache.go",
			Hunks: []review.Hunk{
				{Header: "@@ -1,3 +1,3 @@"},
				{Header: "@@ -10,3 +10,3 @@"},
			},
		}},
	})
	rs.SelectedFile.Set("cache.go")
	tt.Frame()
	a.ch.reg.Run(actions.Entry{ID: "review_next_hunk"})
	if got := rs.SelectedRow.Peek(); got != "h:0" {
		t.Fatalf("expected review_next_hunk to select h:0, got %q", got)
	}
	a.ch.reg.Run(actions.Entry{ID: "review_next_hunk"})
	if got := rs.SelectedRow.Peek(); got != "h:1" {
		t.Fatalf("expected second review_next_hunk to select h:1, got %q", got)
	}
	a.ch.reg.Run(actions.Entry{ID: "review_prev_hunk"})
	if got := rs.SelectedRow.Peek(); got != "h:0" {
		t.Fatalf("expected review_prev_hunk to return to h:0, got %q", got)
	}

	a.openMode("")
	tt.Frame()
	ss := a.st.Session(a.st.Selected.Peek())
	beforeCount := len(ss.Panes.Peek())
	a.ch.reg.Run(actions.Entry{ID: "gui_split_root_right"})
	stageWaitUntil(t, tt, 5*time.Second, "gui_split_root_right created a new pane", func() bool {
		return len(ss.Panes.Peek()) > beforeCount
	})

	a.st.FocusPane(ss.ID, w2)
	tt.Frame()
	a.ch.reg.Run(actions.Entry{ID: "send_to_workspace_2"})
	stageWaitUntil(t, tt, 5*time.Second, "send_to_workspace_2 moved pane to workspace 2", func() bool {
		for _, ws := range ss.Workspaces.Peek() {
			if ws.N == 2 && ws.Panes > 0 {
				return true
			}
		}
		return false
	})

	a.ch.reg.Run(actions.Entry{ID: "gui_switcher"})
	tt.Frame()
	a.ch.reg.Run(actions.Entry{ID: "swap_left"})
	a.ch.reg.Run(actions.Entry{ID: "gui_resize_right"})
	tt.Frame()

	panesNow := ss.Panes.Peek()
	pCount := len(panesNow)
	closeID := ss.Focus.Peek()
	if closeID == "" || !slices.Contains(panesNow, closeID) {
		closeID = panesNow[0]
	}
	a.st.ClosePane(closeID)
	stageWaitUntil(t, tt, 5*time.Second, "pane closed before reopen", func() bool {
		return len(ss.Panes.Peek()) < pCount
	})
	if _, ok := a.st.LastClosedPane(ss.ID); !ok {
		t.Fatal("expected ClosePane to record LastClosedPane")
	}
	a.ch.reg.Run(actions.Entry{ID: "gui_reopen_closed"})
	stageWaitUntil(t, tt, 5*time.Second, "gui_reopen_closed restored pane", func() bool {
		return len(ss.Panes.Peek()) >= pCount
	})

	a.ch.reg.Run(actions.Entry{ID: "pane.browser"})
	stageWaitUntil(t, tt, 5*time.Second, "pane.browser created a browser pane", func() bool {
		for _, id := range ss.Panes.Peek() {
			if p := a.st.Pane(id); p != nil && p.Data.Peek().URL == proto.BlankURL {
				return true
			}
		}
		return false
	})
}
