package review

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

func sameDiff(t *testing.T, got, want *Diff, hunks bool) {
	t.Helper()
	line := func(f File) string {
		s := fmt.Sprintf("%s %s<-%s +%d -%d bin=%v trunc=%v skip=%v", f.Status, f.Path, f.OldPath, f.Added, f.Removed, f.Binary, f.Truncated, f.Skipped)
		if hunks {
			s += fmt.Sprintf(" hunks=%d", len(f.Hunks))
		}
		return s
	}
	var g, w []string
	for _, f := range got.Files {
		g = append(g, line(f))
	}
	for _, f := range want.Files {
		w = append(w, line(f))
	}
	if strings.Join(g, "\n") != strings.Join(w, "\n") {
		t.Fatalf("files differ\nengine:\n%s\ngit:\n%s", strings.Join(g, "\n"), strings.Join(w, "\n"))
	}
	if got.Totals != want.Totals || got.Truncated != want.Truncated {
		t.Fatalf("totals %+v %v, git %+v %v", got.Totals, got.Truncated, want.Totals, want.Truncated)
	}
	if !hunks {
		return
	}
	for i := range got.Files {
		gf, wf := got.Files[i], want.Files[i]
		if gf.oldMode != wf.oldMode || gf.newMode != wf.newMode {
			t.Errorf("%s modes %s %s, git %s %s", gf.Path, gf.oldMode, gf.newMode, wf.oldMode, wf.newMode)
		}
		for h := range gf.Hunks {
			gh, wh := gf.Hunks[h], wf.Hunks[h]
			if gh.Header != wh.Header || len(gh.Lines) != len(wh.Lines) {
				t.Fatalf("%s hunk %d: %q (%d lines), git %q (%d lines)", gf.Path, h, gh.Header, len(gh.Lines), wh.Header, len(wh.Lines))
			}
			for l := range gh.Lines {
				gl, wl := gh.Lines[l], wh.Lines[l]
				gl.HL, wl.HL = nil, nil
				if fmt.Sprint(gl) != fmt.Sprint(wl) {
					t.Fatalf("%s hunk %d line %d:\n%+v\ngit\n%+v", gf.Path, h, l, gl, wl)
				}
			}
		}
	}
}

func compareWithGit(t *testing.T, opt Options, hunks bool) *Diff {
	t.Helper()
	got, err := Build(ctx(t), opt)
	if err != nil {
		t.Fatal(err)
	}
	if got.TreeSHA != "" {
		t.Fatal("the diff went through git, not the engine")
	}
	lim := opt.Limits
	if lim.Files <= 0 {
		lim = DefaultLimits
	}
	want, err := buildWithGit(ctx(t), opt, lim)
	if err != nil {
		t.Fatal(err)
	}
	sameDiff(t, got, want, hunks)
	return got
}

// TestEngineMatchesGit: the in-process diff of a worktree lists the same
// files, counts and hunks as git diff does, for every kind of change.
func TestEngineMatchesGit(t *testing.T) {
	repo := testutil.GitRepo(t)
	write(t, repo, ".gitignore", "*.log\n")
	write(t, repo, "mod.go", "package mod\n\nfunc A() int {\n\treturn 1\n}\n\nfunc B() int {\n\treturn 2\n}\n")
	write(t, repo, "gone.txt", "bye\n")
	write(t, repo, "moved.txt", "one\ntwo\nthree\nfour\nfive\n")
	write(t, repo, "mvd.txt", "alpha\nbeta\ngamma\ndelta\n")
	write(t, repo, "crlf.txt", "a\r\nb\r\nc\r\n")
	write(t, repo, "nonl.txt", "x\ny")
	write(t, repo, "addnl.txt", "x\ny")
	write(t, repo, "run.sh", "echo hi\n")
	write(t, repo, "bin.dat", "a\x00b")
	write(t, repo, "staged.txt", "s\n")
	testutil.Git(t, repo, "add", ".")
	testutil.Git(t, repo, "commit", "-q", "-m", "base")

	write(t, repo, "mod.go", "package mod\n\nfunc A() int {\n\treturn 10\n}\n\nfunc B() int {\n\treturn 2\n}\n\nfunc C() {}\n")
	if err := os.Remove(filepath.Join(repo, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	testutil.Git(t, repo, "mv", "moved.txt", "moved2.txt")
	if err := os.Rename(filepath.Join(repo, "mvd.txt"), filepath.Join(repo, "mvd2.txt")); err != nil {
		t.Fatal(err)
	}
	write(t, repo, "crlf.txt", "a\r\nB\r\nc\r\n")
	write(t, repo, "nonl.txt", "x\nz")
	write(t, repo, "addnl.txt", "x\ny\n")
	if err := os.Chmod(filepath.Join(repo, "run.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, repo, "bin.dat", "a\x00c")
	write(t, repo, "staged.txt", "s\nt\n")
	testutil.Git(t, repo, "add", "staged.txt")
	write(t, repo, "new/untracked.go", "package n\n")
	write(t, repo, "empty.txt", "")
	write(t, repo, "debug.log", "ignored\n")
	if err := os.Symlink("mod.go", filepath.Join(repo, "link")); err != nil {
		t.Fatal(err)
	}

	base, err := ResolveBase(ctx(t), repo, "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []int{0, 3, 8} {
		compareWithGit(t, Options{Dir: repo, Base: base, Context: c}, true)
	}
	compareWithGit(t, Options{Dir: repo, Base: base, Context: 3, Paths: []string{"mod.go", "new"}}, true)
	compareWithGit(t, Options{Dir: repo, Base: base, Context: 3, Limits: Limits{Files: 400, Bytes: 2 << 20, LinesPerFile: 4}}, true)
	compareWithGit(t, Options{Dir: repo, Base: base, Context: 3, Limits: Limits{Files: 3, Bytes: 2 << 20, LinesPerFile: 100}}, true)

	unstaged, err := IndexOptions(ctx(t), repo, IndexUnstaged)
	if err != nil {
		t.Fatal(err)
	}
	unstaged.Context = 3
	compareWithGit(t, unstaged, true)

	testutil.Git(t, repo, "add", "-A")
	testutil.Git(t, repo, "commit", "-q", "-m", "second")
	write(t, repo, "mod.go", "package mod\n")
	write(t, repo, "later.txt", "later\n")
	older, err := ResolveBase(ctx(t), repo, "HEAD~1", "", false)
	if err != nil {
		t.Fatal(err)
	}
	compareWithGit(t, Options{Dir: repo, Base: older, Context: 3}, true)
}

// TestEngineMatchesGitOnRandomEdits: on random edits no file has more
// changed lines than git shows, and every hunk matches both files.
func TestEngineMatchesGitOnRandomEdits(t *testing.T) {
	repo := testutil.GitRepo(t)
	seed := uint64(7)
	if s := os.Getenv("REVIEW_SEED"); s != "" {
		seed, _ = strconv.ParseUint(s, 10, 64)
	}
	r := rand.New(rand.NewPCG(seed, 8))
	text := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = fmt.Sprintf("line %d", r.IntN(n/3+1))
		}
		return out
	}
	files := map[string][]string{}
	for i := range 12 {
		name := fmt.Sprintf("f%02d.txt", i)
		files[name] = text(20 + r.IntN(300))
		write(t, repo, name, strings.Join(files[name], "\n")+"\n")
	}
	testutil.Git(t, repo, "add", ".")
	testutil.Git(t, repo, "commit", "-q", "-m", "base")
	for _, name := range slices.Sorted(maps.Keys(files)) {
		lines := files[name]
		for range r.IntN(30) {
			i := r.IntN(len(lines))
			switch r.IntN(3) {
			case 0:
				lines = append(lines[:i], lines[i+1:]...)
			case 1:
				lines[i] = "changed " + lines[i]
			default:
				lines = append(lines[:i], append([]string{fmt.Sprintf("new %d", r.IntN(50))}, lines[i:]...)...)
			}
		}
		write(t, repo, name, strings.Join(lines, "\n")+"\n")
	}
	base, err := ResolveBase(ctx(t), repo, "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	opt := Options{Dir: repo, Base: base, Context: 3}
	d, err := Build(ctx(t), opt)
	if err != nil {
		t.Fatal(err)
	}
	want, err := buildWithGit(ctx(t), opt, DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Files) != len(want.Files) {
		t.Fatalf("%d files, git lists %d", len(d.Files), len(want.Files))
	}
	for i, f := range d.Files {
		w := want.Files[i]
		if f.Path != w.Path || f.Added-f.Removed != w.Added-w.Removed || f.Added+f.Removed > w.Added+w.Removed {
			t.Fatalf("%s +%d -%d, git %s +%d -%d", f.Path, f.Added, f.Removed, w.Path, w.Added, w.Removed)
		}
	}
	for _, f := range d.Files {
		old, _ := BlobLines(ctx(t), repo, "HEAD", f.Path)
		now, _ := FileLines(repo, f.Path)
		for _, h := range f.Hunks {
			o, n := h.OldStart, h.NewStart
			if h.OldLines == 0 {
				o++
			}
			if h.NewLines == 0 {
				n++
			}
			for _, l := range h.Lines {
				if l.Op != OpAdd {
					if old[o-1] != l.Text {
						t.Fatalf("%s old line %d is %q, hunk says %q", f.Path, o, old[o-1], l.Text)
					}
					o++
				}
				if l.Op != OpDelete {
					if now[n-1] != l.Text {
						t.Fatalf("%s new line %d is %q, hunk says %q", f.Path, n, now[n-1], l.Text)
					}
					n++
				}
			}
		}
	}
}

// TestEngineReusesUnchangedFiles: a second read with one file changed diffs
// that file again and takes the rest from the cache, and the cached diffs
// do not share lines with what the caller got before.
func TestEngineReusesUnchangedFiles(t *testing.T) {
	repo := testutil.GitRepo(t)
	write(t, repo, "a.txt", "a\n")
	write(t, repo, "b.txt", "b\n")
	testutil.Git(t, repo, "add", ".")
	testutil.Git(t, repo, "commit", "-q", "-m", "base")
	write(t, repo, "a.txt", "a\nA\n")
	write(t, repo, "b.txt", "b\nB\n")
	for _, p := range []string{"a.txt", "b.txt"} {
		old := testTime()
		if err := os.Chtimes(filepath.Join(repo, p), old, old); err != nil {
			t.Fatal(err)
		}
	}
	base, err := ResolveBase(ctx(t), repo, "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	e := NewEngine()
	opt := Options{Dir: repo, Base: base, Context: 3, Engine: e}
	first, err := Build(ctx(t), opt)
	if err != nil {
		t.Fatal(err)
	}
	first.Files[0].Hunks[0].Lines[0].Origin = 9
	cached := e.file("b.txt")
	write(t, repo, "a.txt", "a\nA\nAA\n")
	second, err := Build(ctx(t), opt)
	if err != nil {
		t.Fatal(err)
	}
	if cached == nil || e.file("b.txt") != cached {
		t.Error("b.txt was diffed again though it did not change")
	}
	if a := fileOf(t, second, "a.txt"); a.Added != 2 {
		t.Errorf("a.txt = %+v, want the new line counted", a)
	}
	if second.Files[0].Hunks[0].Lines[0].Origin != 0 {
		t.Error("the second read shares lines with the first")
	}
}

// TestEngineCacheStaysUnderItsCap: the blobs and diffs an Engine keeps never
// add up to more than its cap, the oldest going first.
func TestEngineCacheStaysUnderItsCap(t *testing.T) {
	c := newLRU(1000)
	for i := range 100 {
		c.put(fmt.Sprintf("b%d", i), lruItem{size: 90})
		if c.bytes > 1000 {
			t.Fatalf("after %d puts the cache holds %d bytes, over its cap of 1000", i+1, c.bytes)
		}
	}
	if c.get("b0") != nil || c.get("b99") == nil {
		t.Error("the cache dropped the newest item, or kept the oldest")
	}
	c.put("big", lruItem{size: 400})
	if c.get("big") != nil {
		t.Error("the cache kept an item larger than a quarter of its cap")
	}
}

func TestEnginePromotesCountsOnlyFile(t *testing.T) {
	repo := testutil.GitRepo(t)
	for _, p := range []string{"a.txt", "b.txt", "c.txt"} {
		write(t, repo, p, "one\ntwo\n")
	}
	commitAll(t, repo, "base")
	for _, p := range []string{"a.txt", "b.txt", "c.txt"} {
		write(t, repo, p, "one\nchanged\n")
		old := testTime()
		if err := os.Chtimes(filepath.Join(repo, p), old, old); err != nil {
			t.Fatal(err)
		}
	}
	base, err := ResolveBase(ctx(t), repo, "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	e := NewEngine()
	lim := Limits{Files: 1, Bytes: 2 << 20, LinesPerFile: 5000}
	d1, err := Build(ctx(t), Options{Dir: repo, Base: base, Context: 3, Limits: lim, Engine: e})
	if err != nil {
		t.Fatal(err)
	}
	if f := fileOf(t, d1, "c.txt"); !f.Truncated || f.Added != 1 || f.Removed != 1 || len(f.Hunks) != 0 {
		t.Fatalf("first read c.txt = %+v, want truncated counts only", *f)
	}
	compareWithGit(t, Options{Dir: repo, Base: base, Context: 3, Limits: lim, Paths: []string{"c.txt"}, Engine: e}, true)
}

func TestEngineDeletedCacheAndBlobEviction(t *testing.T) {
	repo := testutil.GitRepo(t)
	body := strings.Repeat("alpha beta gamma\n", 40)
	write(t, repo, "a_del.txt", body)
	write(t, repo, "b_mod.txt", strings.Repeat("b line\n", 80))
	write(t, repo, "c_mod.txt", strings.Repeat("c line\n", 80))
	commitAll(t, repo, "base")

	if err := os.Remove(filepath.Join(repo, "a_del.txt")); err != nil {
		t.Fatal(err)
	}
	write(t, repo, "b_mod.txt", strings.Repeat("b new\n", 80))
	write(t, repo, "c_mod.txt", strings.Repeat("c new\n", 80))
	for _, p := range []string{"b_mod.txt", "c_mod.txt"} {
		old := testTime()
		if err := os.Chtimes(filepath.Join(repo, p), old, old); err != nil {
			t.Fatal(err)
		}
	}
	base, err := ResolveBase(ctx(t), repo, "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	e := NewEngine()
	e.cache = newLRU(3000)
	opt := Options{Dir: repo, Base: base, Context: 3, Engine: e}
	for range 3 {
		compareWithGit(t, opt, true)
	}
	write(t, repo, "z_moved.txt", body)
	d := compareWithGit(t, opt, true)
	if f := fileOf(t, d, "z_moved.txt"); f.Status != StatusRenamed || f.OldPath != "a_del.txt" {
		t.Fatalf("z_moved.txt = %+v, want renamed from a_del.txt", *f)
	}
}

func TestEngineDoesNotRediffBytesTruncatedFilesOnWarmRead(t *testing.T) {
	repo := testutil.GitRepo(t)
	rels := make([]string, 6)
	var baseBody strings.Builder
	for i := range 300 {
		fmt.Fprintf(&baseBody, "line %03d %s\n", i, strings.Repeat("z", i%7))
	}
	orig := baseBody.String()
	for i := range rels {
		rels[i] = fmt.Sprintf("f%d.txt", i)
		write(t, repo, rels[i], orig)
	}
	commitAll(t, repo, "base")
	editedLines := strings.Split(orig, "\n")
	for k := 0; k < len(editedLines)-1; k += 30 {
		editedLines[k] += " changed"
	}
	edited := strings.Join(editedLines, "\n")
	old := testTime()
	for _, rel := range rels {
		write(t, repo, rel, edited)
		if err := os.Chtimes(filepath.Join(repo, rel), old, old); err != nil {
			t.Fatal(err)
		}
	}
	base, err := ResolveBase(ctx(t), repo, "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	e := NewEngine()
	opt := Options{Dir: repo, Base: base, Context: 3, Engine: e, Limits: Limits{Files: 400, Bytes: 3000, LinesPerFile: 5000}}
	for range 2 {
		if _, err := Build(ctx(t), opt); err != nil {
			t.Fatal(err)
		}
	}
	before := make(map[string]*cachedFile, len(rels))
	e.mu.Lock()
	for _, rel := range rels {
		before[rel] = e.file(rel)
	}
	e.mu.Unlock()
	d, err := Build(ctx(t), opt)
	if err != nil {
		t.Fatal(err)
	}
	cold, err := Build(ctx(t), Options{Dir: repo, Base: base, Context: 3, Engine: NewEngine(), Limits: opt.Limits})
	if err != nil {
		t.Fatal(err)
	}
	sameDiff(t, d, cold, true)
	truncated := 0
	for _, f := range d.Files {
		if f.Truncated {
			truncated++
		}
	}
	if truncated == 0 {
		t.Fatal("expected byte-limit truncation on warm read")
	}
	redone := 0
	e.mu.Lock()
	for _, rel := range rels {
		if e.file(rel) != before[rel] {
			redone++
		}
	}
	e.mu.Unlock()
	if redone > 0 {
		t.Fatalf("warm read re-diffed %d byte-truncated files", redone)
	}
	opt.Limits.Bytes = 2 << 20
	expanded := compareWithGit(t, opt, true)
	if expanded.Truncated {
		t.Fatal("expected all files promoted after raising byte limit")
	}
}
