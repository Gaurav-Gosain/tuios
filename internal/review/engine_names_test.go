//go:build unix

package review

import (
	"context"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
	"github.com/Gaurav-Gosain/tuios/internal/worktree"
)

// TestOriginsReadAnyFileName: the added lines of a file get their author
// whatever the file is called, a name with a line break included, and so do
// the files listed after it. The step to the working files and the same step
// to a tree agree.
func TestOriginsReadAnyFileName(t *testing.T) {
	names := []string{
		"a first.txt", "b\nbroken.txt", "b two  spaces blob 7", "c\ttab.txt", "d\"quote\\.txt",
		"e\r", "f\nx blob 3", "g\n+++ b/z last.txt\n@@ -1,0 +1,9 @@", "h-é.txt", "i\x01.txt", "z last.txt",
	}
	repo := testutil.GitRepo(t)
	for _, p := range names {
		write(t, repo, p, "old "+p+"\nkept\n")
	}
	commitAll(t, repo, "base")
	head := strings.TrimSpace(testutil.Git(t, repo, "rev-parse", "HEAD"))
	for _, p := range names {
		write(t, repo, p, "kept\nnew\n")
	}
	names = append(names, "new\none.txt", "new two.txt")
	for _, p := range names[len(names)-2:] {
		write(t, repo, p, "new\n")
	}
	tree, _, err := worktree.SnapshotTree(ctx(t), repo, 0)
	if err != nil {
		t.Fatal(err)
	}
	e := NewEngine()
	steps := map[string]OriginDiffs{
		"working files": func(ctx context.Context, from, _ string, paths []string) (string, error) {
			return WorkStepDiff(ctx, repo, from, paths, e)
		},
		"tree": func(ctx context.Context, from, _ string, paths []string) (string, error) {
			return StepDiff(ctx, repo, from, tree, paths)
		},
	}
	for range 2 {
		for kind, read := range steps {
			d := buildUncommitted(t, repo, nil)
			if err := Origins(ctx(t), d.Files, []OriginStep{{From: head, Author: 4}}, read, 0); err != nil {
				t.Fatalf("%s: %v", kind, err)
			}
			for _, p := range names {
				f := fileOf(t, d, p)
				if f.Added != 1 {
					t.Errorf("%s: %q adds %d lines, want 1", kind, p, f.Added)
				}
				for _, l := range f.Hunks[0].Lines {
					if l.Op == OpAdd && l.Origin != 5 {
						t.Errorf("%s: the new line of %q has origin %d, want 5", kind, p, l.Origin)
					}
				}
			}
		}
	}
}
