package worktree

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/childproc"
	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

func TestCommitStaged(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := testutil.GitRepo(t)
	ctx := t.Context()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0755); err != nil {
			t.Fatal(err)
		}
	}
	git := func(args ...string) string { return testutil.Git(t, dir, args...) }
	write("other", "untracked\n")
	if _, err := CommitChanges(ctx, dir, "empty", true, ""); !errors.Is(err, ErrNothingToCommit) {
		t.Fatal(err)
	}
	write("README", "first\nhello\n")
	git("add", "README")
	saved := git("write-tree")
	write("README", "first\nhello\nlast\n")
	if runtime.GOOS != "windows" {
		write(".git/hooks/pre-commit", "#!/bin/sh\ngit add other\nexit 1\n")
		if _, err := CommitChanges(childproc.AsPerson(ctx), dir, "refused", true, ""); err == nil || git("write-tree") != saved {
			t.Fatal("hook did not refuse or index changed")
		}
	}
	if _, err := CommitChanges(ctx, dir, "part", true, ""); err != nil {
		t.Fatal(err)
	}
	if git("rev-parse", "HEAD^{tree}") != saved || git("status", "--porcelain") != "M README\n?? other" {
		t.Fatal("committed more than the index")
	}
	if _, err := CommitChanges(ctx, dir, "again", true, ""); !errors.Is(err, ErrNothingToCommit) {
		t.Fatal(err)
	}
	if _, err := CommitAll(ctx, dir, "rest"); err != nil || git("status", "--porcelain") != "" {
		t.Fatal("commit all", err)
	}
}

func TestCommitRejectsStalePreview(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := testutil.GitRepo(t)
	ctx := t.Context()
	if err := os.WriteFile(filepath.Join(dir, "README"), []byte("new"), 0644); err != nil {
		t.Fatal(err)
	}
	tree, _, err := SnapshotTree(ctx, dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	testutil.Git(t, dir, "add", "README")
	if _, err := CommitChanges(ctx, dir, "all", false, tree); err == nil {
		t.Fatal("staging changed the scope")
	}
	if _, err := CommitChanges(ctx, dir, "part", true, "stale"); err == nil {
		t.Fatal("accepted a stale preview")
	}
	if _, err := CommitChanges(ctx, dir, "part", true, tree); err != nil {
		t.Fatal(err)
	}
}
