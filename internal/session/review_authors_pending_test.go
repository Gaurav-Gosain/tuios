package session

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/worktree"
)

// TestAuthorsThatTakeLongArePending: when the checkpoints are not read in time,
// the answer says that the authors are pending, the daemon reads on by itself,
// and a later answer has them.
func TestAuthorsThatTakeLongArePending(t *testing.T) {
	d, _, repo, _, c, _, _ := reviewFixture(t)
	if _, _, err := worktree.SaveCheckpoint(t.Context(), repo, worktree.CheckpointMeta{Pane: "gone", Turn: 3}, 0); err != nil {
		t.Fatal(err)
	}
	late, cancel := context.WithCancel(t.Context())
	cancel()
	if turns, err := d.reviewTurns(late, repo, true); !errors.Is(err, errAuthorsPending) {
		t.Fatalf("a read that ran out of time gave %d turns, %v", len(turns), err)
	}
	waitUntil(t, func() bool {
		d.checkpoints.mu.Lock()
		defer d.checkpoints.mu.Unlock()
		return !d.checkpoints.warming[repo]
	}, "the daemon never read the checkpoints to the end")
	if err := os.WriteFile(filepath.Join(repo, "README"), []byte("changed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	turns, err := d.reviewTurns(t.Context(), repo, true)
	if err != nil || len(turns) != 1 || turns[0].Turn != 3 {
		t.Fatalf("after the read: %+v, %v", turns, err)
	}
	res := result(t, callP(c, t, "review-diff", map[string]any{"dir": repo, "uncommitted": true, "origins": true}))
	if authors, _ := res["authors"].([]any); len(authors) != 2 || res["authors_pending"] != nil {
		t.Fatalf("review-diff answers authors %v, pending %v, want the person and the closed pane", res["authors"], res["authors_pending"])
	}
	if turns, err := d.reviewTurns(t.Context(), t.TempDir(), true); err == nil || errors.Is(err, errAuthorsPending) {
		t.Fatalf("a folder in no repository gave %d turns, %v, want git's error", len(turns), err)
	}
}

// TestReviewDiffSaysThatAuthorsArePending: while git still reads the
// checkpoints, review-diff answers with the diff and says that the authors are
// pending. A later answer has them.
func TestReviewDiffSaysThatAuthorsArePending(t *testing.T) {
	_, _, repo, _, c, _, _ := reviewFixture(t)
	cp, _, err := worktree.SaveCheckpoint(t.Context(), repo, worktree.CheckpointMeta{Pane: "gone", Turn: 3}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "README"), []byte("changed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	gate := filepath.Join(bin, "gate")
	if out, err := exec.Command("mkfifo", gate).CombinedOutput(); err != nil {
		t.Skipf("this machine makes no named pipe: %v: %s", err, out)
	}
	script := fmt.Sprintf(`#!/bin/sh
case "$*" in
*"--no-notes"*"--stdin")
	read -r first
	if [ "$first" = "%s" ]; then read -r _ < "%s"; fi
	{ echo "$first"; cat; } | "%s" "$@" ;;
*) exec "%s" "$@" ;;
esac
`, cp.Commit, gate, git, git)
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	hold, err := os.OpenFile(gate, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hold.Close() }()
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	ask := func() map[string]any {
		return result(t, callP(c, t, "review-diff", map[string]any{"dir": repo, "uncommitted": true, "origins": true}))
	}
	res := ask()
	if files, _ := res["files"].([]any); len(files) == 0 || res["authors_pending"] != true || res["authors"] != nil {
		t.Fatalf("while git reads, review-diff answers %d files, authors %v, pending %v", len(files), res["authors"], res["authors_pending"])
	}
	if _, err := hold.WriteString(strings.Repeat("\n", 1000)); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		res = ask()
		return res["authors_pending"] == nil
	}, "the authors stayed pending")
	if authors, _ := res["authors"].([]any); len(authors) != 2 {
		t.Fatalf("the later answer has authors %v, want the person and the closed pane", res["authors"])
	}
}
