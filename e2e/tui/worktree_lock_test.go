package tuie2e

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
	"github.com/Gaurav-Gosain/tuitest"
	"tuios.dev/shot"
)

// TestWorktreeLockShowsAndUnlocks covers a worktree an agent locked with git
// worktree lock. Claude Code names its own pid in the reason, so a lock whose
// process is gone is stale and a lock whose process runs is live. worktree ls
// and the rail show both, the rail's menu unlocks the stale one after one
// confirm, and a live one needs a second confirm, or --force on the CLI. git
// is the authority on whether a worktree is still locked.
//
// Artifacts: transcript.txt with every tuios call, and PNG frames of the rail,
// the stale dialog and the live dialog's second confirm.
func TestWorktreeLockShowsAndUnlocks(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	repo := testutil.GitRepo(t)
	t.Setenv("TUIOS_WORKTREE_DIR", filepath.Join(base, "worktrees"))
	tr := newCheckpointTranscript(t, base, repo)

	tr.ok("new", "plain", "--detach")
	tr.ok("worktree", "new", "alpha", "--repo", repo, "--detach")
	tr.ok("worktree", "new", "beta", "--repo", repo, "--detach")
	tr.ok("worktree", "new", "gamma", "--repo", repo, "--detach")
	liveDir := filepath.Join(base, "worktrees", "repo", "alpha")
	staleDir := filepath.Join(base, "worktrees", "repo", "beta")
	holdDir := filepath.Join(base, "worktrees", "repo", "gamma")

	holder := exec.Command("sleep", "600")
	if err := holder.Start(); err != nil {
		t.Fatalf("start the process that holds the live lock: %v", err)
	}
	livePID := holder.Process.Pid
	t.Cleanup(func() {
		_ = holder.Process.Kill()
		_ = holder.Wait()
	})
	gone := exec.Command("true")
	if err := gone.Run(); err != nil {
		t.Fatalf("run the process that left the stale lock: %v", err)
	}
	stalePID := gone.ProcessState.Pid()

	liveReason := "claude agent a1 (pid " + strconv.Itoa(livePID) + ")"
	staleReason := "claude agent a2 (pid " + strconv.Itoa(stalePID) + ")"
	testutil.Git(t, repo, "worktree", "lock", "--reason", liveReason, liveDir)
	testutil.Git(t, repo, "worktree", "lock", "--reason", staleReason, staleDir)
	testutil.Git(t, repo, "worktree", "lock", "--reason", "a person holds it", holdDir)
	tr.log("locked alpha by pid %d (running), beta by pid %d (gone), gamma with no pid", livePID, stalePID)

	type row struct {
		Session    string `json:"session"`
		Locked     bool   `json:"locked"`
		LockReason string `json:"lock_reason"`
		LockStale  bool   `json:"lock_stale"`
	}
	list := func() map[string]row {
		t.Helper()
		out := tr.ok("worktree", "ls", "--json")
		var rows []row
		if err := json.Unmarshal([]byte(out), &rows); err != nil {
			t.Fatalf("worktree ls --json printed no JSON: %v\n%s", err, out)
		}
		m := map[string]row{}
		for _, r := range rows {
			m[r.Session] = r
		}
		return m
	}
	want := func(session string, locked, stale bool, reason string) {
		t.Helper()
		r := list()[session]
		if r.Locked != locked || r.LockStale != stale || r.LockReason != reason {
			t.Fatalf("%s: locked=%v stale=%v reason=%q, want locked=%v stale=%v reason=%q",
				session, r.Locked, r.LockStale, r.LockReason, locked, stale, reason)
		}
	}
	gitLocked := func(dir string) bool {
		t.Helper()
		out := testutil.Git(t, repo, "worktree", "list", "--porcelain")
		for block := range strings.SplitSeq(out, "\n\n") {
			if strings.HasPrefix(block, "worktree "+dir+"\n") {
				return strings.Contains(block, "\nlocked")
			}
		}
		t.Fatalf("git lists no worktree at %s:\n%s", dir, out)
		return false
	}

	want("repo-alpha", true, false, liveReason)
	want("repo-beta", true, true, staleReason)
	want("repo-gamma", true, false, "a person holds it")
	want("plain", false, false, "")
	table := tr.ok("worktree", "ls")
	if !strings.Contains(table, "LOCK") || !strings.Contains(table, "stale lock") || !strings.Contains(table, staleReason) {
		t.Fatalf("worktree ls shows no LOCK column with the stale lock and its reason:\n%s", table)
	}

	if out, err := tr.run("worktree", "unlock", "repo-alpha", "--yes"); err == nil || !strings.Contains(out, "--force") {
		t.Fatalf("worktree unlock of a live lock without --force: err=%v, want a refusal that names --force:\n%s", err, out)
	}
	if !gitLocked(liveDir) {
		t.Fatal("a refused unlock unlocked the live worktree")
	}

	term := startIn(t, base, startOpts{args: []string{"attach", "plain"}})
	if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 1 }, bootTimeout); err != nil {
		t.Fatalf("client never attached: %v\n%s", err, term.Snapshot())
	}
	windowManagementMode(t, term)
	toggleSidebarViaPalette(t, term)
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		live, stale := railLineWith(s, "alpha"), railLineWith(s, "beta")
		return live >= 0 && stale >= 0 &&
			strings.Contains(s.Line(stale), "stale lock") &&
			strings.Contains(s.Line(live), "locked") && !strings.Contains(s.Line(live), "stale")
	}, uiTimeout); err != nil {
		t.Fatalf("the rail does not tag alpha locked and beta stale lock: %v\n%s", err, term.Snapshot())
	}
	dir := artifactDir(t)
	savePNG(t, term.Screen(), shot.XTermPalette(), dir, "rail-locks")

	openUnlock := func(branch, title string) {
		t.Helper()
		col, r := findOnScreen(t, term, branch)
		mouseClick(t, term, col, r, tuitest.MouseRight, 0)
		if err := term.WaitForText("Unlock worktree...", uiTimeout); err != nil {
			t.Fatalf("the menu of %s offers no unlock: %v\n%s", branch, err, term.Snapshot())
		}
		col, r = findOnScreen(t, term, "Unlock worktree...")
		mouseClick(t, term, col, r, tuitest.MouseLeft, 0)
		if err := term.WaitForText(title, uiTimeout); err != nil {
			t.Fatalf("the unlock row of %s opened no dialog titled %q: %v\n%s", branch, title, err, term.Snapshot())
		}
	}
	yes := func() {
		t.Helper()
		dialogReady(t)
		if err := term.SendKeys(tuitest.Down, tuitest.Enter); err != nil {
			t.Fatalf("choose Yes: %v", err)
		}
	}

	openUnlock("beta", "Unlock the worktree?")
	if err := term.WaitForText("is gone", uiTimeout); err != nil {
		t.Fatalf("the stale dialog does not say the process is gone: %v\n%s", err, term.Snapshot())
	}
	savePNG(t, term.Screen(), shot.XTermPalette(), dir, "unlock-stale")
	yes()
	waitUntil(t, "one Yes unlocks the stale worktree", uiTimeout, func() (bool, string) {
		return !gitLocked(staleDir), term.Snapshot()
	})
	tr.log("the rail unlocked beta after one confirm")
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		r := railLineWith(s, "beta")
		return r >= 0 && !strings.Contains(s.Line(r), "lock")
	}, uiTimeout); err != nil {
		t.Fatalf("the rail still tags beta after the unlock: %v\n%s", err, term.Snapshot())
	}

	openUnlock("alpha", "Unlock the worktree?")
	if err := term.WaitForText("still runs", uiTimeout); err != nil {
		t.Fatalf("the live dialog does not say the process runs: %v\n%s", err, term.Snapshot())
	}
	yes()
	if err := term.WaitForText("Unlock a live lock?", uiTimeout); err != nil {
		t.Fatalf("one Yes on a live lock did not ask a second time: %v\n%s", err, term.Snapshot())
	}
	if !gitLocked(liveDir) {
		t.Fatal("the first Yes on a live lock unlocked it")
	}
	savePNG(t, term.Screen(), shot.XTermPalette(), dir, "unlock-live-second")
	if err := term.SendKeys(tuitest.Esc); err != nil {
		t.Fatalf("close the second confirm: %v", err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return railLineWith(s, "Unlock a live lock?") < 0
	}, uiTimeout); err != nil {
		t.Fatalf("Esc did not close the second confirm: %v\n%s", err, term.Snapshot())
	}
	if !gitLocked(liveDir) {
		t.Fatal("Esc on the second confirm unlocked the live worktree")
	}
	tr.log("the live lock stays after one Yes and an Esc")

	tr.ok("worktree", "unlock", "repo-alpha", "--force", "--yes")
	if gitLocked(liveDir) {
		t.Fatal("worktree unlock --force --yes left the live worktree locked")
	}
	want("repo-alpha", false, false, "")
}
