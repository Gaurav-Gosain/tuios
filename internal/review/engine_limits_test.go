package review

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

func commitAll(t *testing.T, repo, msg string) {
	t.Helper()
	testutil.Git(t, repo, "add", "-A")
	testutil.Git(t, repo, "commit", "-q", "-m", msg)
}

func grow(t *testing.T, repo, name string, size int64) {
	t.Helper()
	if err := os.Truncate(filepath.Join(repo, name), size); err != nil {
		t.Fatal(err)
	}
}

func buildUncommitted(t *testing.T, repo string, e *Engine) *Diff {
	t.Helper()
	base, err := ResolveBase(ctx(t), repo, "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	d, err := Build(ctx(t), Options{Dir: repo, Base: base, Context: 3, Engine: e})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func wantSkipped(t *testing.T, d *Diff, path, status, reason string) {
	t.Helper()
	f := fileOf(t, d, path)
	if !f.Skipped || f.Status != status || f.SkipReason != reason || f.Binary || f.Added+f.Removed+len(f.Hunks) != 0 {
		t.Errorf("%s = %+v, want it listed as %s, skipped as %q, with no counts and no hunks", path, *f, status, reason)
	}
}

// TestReviewListsALargeTrackedFileWithoutReadingIt: a tracked file past the
// size limit, on either side of the diff, is listed as skipped with the
// reason, and the rest of the diff is there. Neither side is read into memory.
func TestReviewListsALargeTrackedFileWithoutReadingIt(t *testing.T) {
	for _, viaGit := range []bool{false, true} {
		repo := testutil.GitRepo(t)
		if viaGit {
			write(t, repo, ".gitmodules", "")
		}
		write(t, repo, "grew", "a\n")
		write(t, repo, "shrank", "")
		write(t, repo, "gone", "")
		write(t, repo, "small.txt", "a\n")
		grow(t, repo, "shrank", (sideMaxMB+5)<<20)
		grow(t, repo, "gone", (sideMaxMB+6)<<20)
		commitAll(t, repo, "base")
		grow(t, repo, "grew", (sideMaxMB+7)<<20)
		write(t, repo, "shrank", "a\n")
		write(t, repo, "small.txt", "b\n")
		if err := os.Remove(filepath.Join(repo, "gone")); err != nil {
			t.Fatal(err)
		}

		e := NewEngine()
		for range 2 {
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			d := buildUncommitted(t, repo, e)
			runtime.ReadMemStats(&after)
			if engine := d.TreeSHA == ""; engine == viaGit {
				t.Fatalf("the diff went through the engine: %v, want %v", engine, !viaGit)
			}
			wantSkipped(t, d, "grew", StatusModified, "larger than 50 MB")
			wantSkipped(t, d, "shrank", StatusModified, "larger than 50 MB")
			wantSkipped(t, d, "gone", StatusDeleted, "larger than 50 MB")
			if f := fileOf(t, d, "small.txt"); f.Added != 1 || f.Removed != 1 {
				t.Errorf("small.txt = %+v, want one line changed", *f)
			}
			if mb := (after.TotalAlloc - before.TotalAlloc) >> 20; mb > 10 {
				t.Errorf("the review allocated %d MiB, want the large files left alone", mb)
			}
		}
	}
}

// TestReviewBoundsLinesAndTheWholeRead: a small file of very many lines is
// skipped, and so are the files past what one diff may read together, while
// the ones before them keep their hunks.
func TestReviewBoundsLinesAndTheWholeRead(t *testing.T) {
	repo := testutil.GitRepo(t)
	for _, p := range []string{"a.txt", "b.txt", "c.txt", "lines.txt"} {
		write(t, repo, p, "old\n")
	}
	commitAll(t, repo, "base")
	write(t, repo, "a.txt", strings.Repeat("a", 500)+"\n")
	write(t, repo, "b.txt", strings.Repeat("b", 500)+"\n")
	write(t, repo, "c.txt", strings.Repeat("c", 500)+"\n")
	write(t, repo, "lines.txt", strings.Repeat("\n", 150))
	e := NewEngine()
	e.limit = readLimits{side: 1000, total: 1200, lines: 100, time: fileTime}
	d := buildUncommitted(t, repo, e)
	for _, p := range []string{"a.txt", "b.txt"} {
		if f := fileOf(t, d, p); f.Skipped || f.Added != 1 {
			t.Errorf("%s = %+v, want its line", p, *f)
		}
	}
	wantSkipped(t, d, "c.txt", StatusModified, skipTogether)
	wantSkipped(t, d, "lines.txt", StatusModified, skipLines)
}

// TestReviewCutsOneVeryLongLine: a file whose changed lines alone are longer
// than the diff's text limit is cut to its counts, as git's own diff is.
func TestReviewCutsOneVeryLongLine(t *testing.T) {
	repo := testutil.GitRepo(t)
	write(t, repo, "min.js", "a\n")
	commitAll(t, repo, "base")
	write(t, repo, "min.js", strings.Repeat("x", DefaultLimits.Bytes+1)+"\n")
	base, err := ResolveBase(ctx(t), repo, "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	d := compareWithGit(t, Options{Dir: repo, Base: base, Context: 3}, true)
	if f := fileOf(t, d, "min.js"); !f.Truncated || f.Added != 1 || len(f.Hunks) != 0 {
		t.Errorf("min.js = added %d, truncated %v, %d hunks, want its counts only", f.Added, f.Truncated, len(f.Hunks))
	}
}

// TestWorkStepDiffDropsALargeFile: a file past the size limit on either side
// of a step gives the step no text, and what earlier steps said of its lines
// is dropped.
func TestWorkStepDiffDropsALargeFile(t *testing.T) {
	repo := testutil.GitRepo(t)
	write(t, repo, "grew", "a\n")
	write(t, repo, "shrank", "")
	write(t, repo, "small.txt", "a\n")
	grow(t, repo, "shrank", (sideMaxMB+5)<<20)
	commitAll(t, repo, "base")
	grow(t, repo, "grew", (sideMaxMB+5)<<20)
	write(t, repo, "shrank", "a\n")
	write(t, repo, "small.txt", "b\n")
	want := "diff --git a/grew b/grew\n--- a/grew\n+++ /dev/null\n" +
		"diff --git a/shrank b/shrank\n--- a/shrank\n+++ /dev/null\n" +
		"diff --git a/small.txt b/small.txt\n--- a/small.txt\n+++ b/small.txt\n@@ -1,1 +1,1 @@\n-a\n+b\n"
	e := NewEngine()
	for range 2 {
		out, err := WorkStepDiff(ctx(t), repo, "HEAD", []string{"grew", "shrank", "small.txt"}, e)
		if err != nil {
			t.Fatal(err)
		}
		if out != want {
			t.Errorf("step diff = %q, want %q", out, want)
		}
	}
}

func TestEnginePromoteCountsOnlyRespectsOldBlobReadBudget(t *testing.T) {
	repo := testutil.GitRepo(t)
	body := func(ch string, lines int) string {
		return strings.Repeat(strings.Repeat(ch, 13)+"\n", lines)
	}
	write(t, repo, "a.txt", body("a", 40))
	write(t, repo, "b.txt", body("b", 40))
	write(t, repo, "c.txt", body("c", 65))
	commitAll(t, repo, "base")
	write(t, repo, "a.txt", body("A", 40))
	write(t, repo, "b.txt", body("B", 40))
	old := testTime()
	for _, rel := range []string{"a.txt", "b.txt"} {
		if err := os.Chtimes(filepath.Join(repo, rel), old, old); err != nil {
			t.Fatal(err)
		}
	}
	base, err := ResolveBase(ctx(t), repo, "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	e := NewEngine()
	e.limit.total = int64(2*len(body("a", 40)) + 2*len(body("b", 40)) + 10)
	opt := Options{Dir: repo, Base: base, Context: 3, Engine: e, Limits: Limits{Files: 1, Bytes: 2 << 20, LinesPerFile: 5000}}
	d1, err := Build(ctx(t), opt)
	if err != nil {
		t.Fatal(err)
	}
	if f := fileOf(t, d1, "b.txt"); !f.Truncated || f.Skipped {
		t.Fatalf("first read b.txt = %+v, want truncated counts-only", *f)
	}
	write(t, repo, "c.txt", body("C", 65))
	if err := os.Chtimes(filepath.Join(repo, "c.txt"), old, old); err != nil {
		t.Fatal(err)
	}
	opt.Limits.Files = 3
	d2, err := Build(ctx(t), opt)
	if err != nil {
		t.Fatal(err)
	}
	wantSkipped(t, d2, "b.txt", StatusModified, skipTogether)
	if f := fileOf(t, d2, "c.txt"); f.Skipped || f.Added != 65 {
		t.Fatalf("second read c.txt = %+v, want diffed within budget", *f)
	}
}
