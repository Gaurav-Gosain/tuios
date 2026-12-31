package session

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

func TestShipCommitStaged(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	_, _, dir, _, c, win, _ := reviewFixture(t)
	writeIn(t, dir, "README", "hello\nstaged\n")
	testutil.Git(t, dir, "add", "README")
	tree := testutil.Git(t, dir, "write-tree")
	writeIn(t, dir, "README", "hello\nstaged\nmore\n")
	writeIn(t, dir, "other", "keep\n")
	params := map[string]any{"session": "work", "window": win, "message": "part", "staged": true}
	result(t, callP(c, t, "ship-commit", params))
	if got := testutil.Git(t, dir, "rev-parse", "HEAD^{tree}"); got != tree {
		t.Fatal("commit included unstaged changes")
	}
	mustRefuse(t, callP(c, t, "ship-commit", params), ErrVerbNothingToCommit, "empty index")
	delete(params, "staged")
	result(t, callP(c, t, "ship-commit", params))
	if got := testutil.Git(t, dir, "status", "--porcelain"); got != "" {
		t.Fatal(got)
	}
}
