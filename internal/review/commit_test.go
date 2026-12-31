package review

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

func TestPreviewCommit(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := testutil.GitRepo(t)
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("README", "hello\nfirst\n")
	write("other", "next\n")
	p, err := PreviewCommit(t.Context(), dir)
	if err != nil || p.Staged || len(p.Files) != 2 {
		t.Fatal(p, err)
	}
	testutil.Git(t, dir, "add", "README")
	write("README", "hello\nfirst\nlast\n")
	p, err = PreviewCommit(t.Context(), dir)
	if err != nil || !p.Staged || len(p.Files) != 1 || p.Files[0].Added != 1 || p.Other != 1 || p.Tree != testutil.Git(t, dir, "write-tree") {
		t.Fatal(p, err)
	}
}

func TestCommitStatusRequiresSupport(t *testing.T) {
	p := &CommitPreview{Tree: "abc", Files: []File{{Path: "one"}}}
	if p.Summary() != "Commits all changes." {
		t.Fatal(p.Summary())
	}
	for _, s := range []CommitStatus{{}, {Preview: p}, {SupportsStaged: true}, {SupportsStaged: true, Preview: &CommitPreview{Tree: "abc", Staged: true}}} {
		if s.Check(p) == nil {
			t.Fatalf("accepted unsafe status %+v", s)
		}
	}
}
