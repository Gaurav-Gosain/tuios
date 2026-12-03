package tuie2e

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
	"github.com/Gaurav-Gosain/tuitest"
)

// TestCockpitCardShowsItsPanesBranch runs two agent panes in one session,
// each in its own worktree on its own branch. Each Inbox card names the
// branch of its own pane.
//
// How this could pass wrongly, written down first:
//   - Every card could show the branch of the session's first window. The
//     first window sits in the api-auth worktree, so the docs-cli card must
//     not say agent/api-auth.
//   - A card could show no branch at all. Each card must name one.
//
// Negative control, recorded in NEGATIVE_CONTROLS.md: on main the docs-cli
// card says agent/api-auth.
func TestCockpitCardShowsItsPanesBranch(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	useShippedLooks(base)
	repo := testutil.GitRepo(t)
	trees := map[string]string{}
	for _, name := range []string{"api-auth", "docs-cli"} {
		trees[name] = filepath.Join(base, "trees", name)
		testutil.Git(t, repo, "worktree", "add", "-q", "-b", "agent/"+name, trees[name])
	}
	if out, err := tuiosCLI(t, base, "new", "crew", "--detach", "--cwd", trees["api-auth"]); err != nil {
		t.Fatalf("create crew: %v\n%s", err, out)
	}
	for _, name := range []string{"api-auth", "docs-cli"} {
		if out, err := tuiosCLI(t, base, "new-window", name, "-s", "crew", "--cwd", trees[name], "--", "/bin/sh", "-c", "sleep 900"); err != nil {
			t.Fatalf("open %s: %v\n%s", name, err, out)
		}
		waitUntil(t, "the folder of "+name, uiTimeout, func() (bool, string) {
			out, _ := tuiosCLI(t, base, "list-windows", "-s", "crew", "--json")
			var res struct {
				Windows []struct {
					Name string `json:"display_name"`
					Cwd  string `json:"cwd"`
				} `json:"windows"`
			}
			_ = json.Unmarshal([]byte(out), &res)
			for _, w := range res.Windows {
				if w.Name == name && w.Cwd != "" {
					return true, w.Cwd
				}
			}
			return false, out
		})
		if out, err := tuiosCLI(t, base, "set-agent-state", "idle", "-s", "crew", "-w", name, "--harness", "claude-code"); err != nil {
			t.Fatalf("report %s: %v\n%s", name, err, out)
		}
	}
	term := startIn(t, base, startOpts{args: []string{"attach", "crew"}, cols: 200, rows: 50, shippedLooks: true})
	if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) >= 1 }, bootTimeout); err != nil {
		t.Fatalf("client never attached: %v\n%s", err, term.Snapshot())
	}
	windowManagementMode(t, term)
	if out, err := tuiosCLI(t, base, "focus-window", "-s", "crew", "api-auth"); err != nil {
		t.Fatalf("focus api-auth: %v\n%s", err, out)
	}
	sendKeys(t, term, tuitest.Ctrl('b'), "i")
	headerBranch := func(s tuitest.Screen, name string) string {
		_, rows := s.Size()
		named := false
		for r := range rows {
			line := []rune(s.Line(r))
			if len(line) <= 56 {
				continue
			}
			detail := string(line[56:])
			if strings.Contains(detail, "Thread ") {
				break
			}
			if strings.Contains(detail, name+" ") {
				named = true
			}
			for _, b := range []string{"agent/api-auth", "agent/docs-cli"} {
				if named && strings.Contains(detail, b) {
					return b
				}
			}
		}
		return ""
	}
	waitText(t, term, "both cards", "api-auth", "docs-cli")
	for i, name := range []string{"api-auth", "docs-cli"} {
		if i > 0 {
			sendKeys(t, term, "j")
		}
		if err := term.WaitFor(func(s tuitest.Screen) bool { return headerBranch(s, name) != "" }, uiTimeout); err != nil {
			t.Fatalf("ASSERTION: the %s card shows no branch: %v\n%s", name, err, term.Snapshot())
		}
		if err := term.WaitFor(func(s tuitest.Screen) bool { return headerBranch(s, name) == "agent/"+name }, uiTimeout); err != nil {
			t.Fatalf("ASSERTION: the %s card shows %q, want agent/%s\n%s", name, headerBranch(term.Screen(), name), name, term.Snapshot())
		}
		saveCockpitFrames(t, term, "cockpit-pane-branch-"+name)
	}
	alive(t, term, "after the per-pane branches")
}
