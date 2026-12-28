package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/review"
	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

const stageTestFile = "list.txt"

type stageRepo struct {
	t     *testing.T
	root  string
	whole review.File
	head  string
	hunks []string
	calls []string
}

func newStageRepo(t *testing.T, root, base, work string) *stageRepo {
	t.Helper()
	s := &stageRepo{t: t, root: root}
	s.write(base)
	testutil.Git(t, root, "add", "-A")
	testutil.Git(t, root, "commit", "-q", "--allow-empty", "-m", "base")
	s.write(work)
	files, err := s.diff(map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		return s
	}
	s.whole = files[0]
	s.head = "diff --git a/list.txt b/list.txt\n--- a/list.txt\n+++ b/list.txt\n"
	for _, h := range s.whole.Hunks {
		var b strings.Builder
		b.WriteString(h.Header + "\n")
		for _, l := range h.Lines {
			b.WriteString(map[string]string{review.OpContext: " ", review.OpAdd: "+", review.OpDelete: "-"}[l.Op] + l.Text + "\n")
			if l.NoNewline {
				b.WriteString("\\ No newline at end of file\n")
			}
		}
		s.hunks = append(s.hunks, b.String())
	}
	return s
}

func stageGit(t *testing.T, dir string, env []string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir, cmd.Env = dir, append(os.Environ(), env...)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %s: %v", strings.Join(args, " "), err)
	}
	return string(out)
}

func (s *stageRepo) write(text string) {
	s.t.Helper()
	if err := os.WriteFile(filepath.Join(s.root, stageTestFile), []byte(text), 0o644); err != nil {
		s.t.Fatal(err)
	}
}

func (s *stageRepo) git(args ...string) string {
	s.t.Helper()
	return stageGit(s.t, s.root, nil, args...)
}

func (s *stageRepo) diff(params map[string]any) ([]review.File, error) {
	opt := review.Options{Dir: s.root}
	mode, _ := params["index"].(string)
	var err error
	if mode != "" {
		opt, err = review.IndexOptions(s.t.Context(), s.root, mode)
	} else {
		opt.Base, err = review.ResolveBase(s.t.Context(), s.root, "", "", true)
	}
	if err != nil {
		return nil, err
	}
	opt.Context = 3
	if n, ok := params["context"].(int); ok {
		opt.Context = n
	}
	d, err := review.Build(s.t.Context(), opt)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(d.Files)
	if err != nil {
		return nil, err
	}
	var files []review.File
	return files, json.Unmarshal(raw, &files)
}

func (s *stageRepo) stage(params map[string]any) (review.StageUndo, error) {
	raw, err := json.Marshal(params)
	if err != nil {
		return review.StageUndo{}, err
	}
	s.calls = append(s.calls, string(raw)+"\n"+s.git("diff", "--cached")+s.git("diff"))
	var p reviewStageParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return review.StageUndo{}, err
	}
	lines := 3
	if p.Context != nil {
		lines = *p.Context
	}
	var undo reviewUndo
	var verr *verbError
	if p.Action == "undo" {
		undo, verr = reviewStageUndo(s.t.Context(), s.root, *p.Undo)
	} else {
		undo, verr = reviewStageChange(s.t.Context(), s.root, p, lines, 1<<20)
	}
	if verr != nil {
		return review.StageUndo{}, errors.New(verr.Message)
	}
	var out review.StageUndo
	raw, err = json.Marshal(undo)
	if err != nil {
		return out, err
	}
	return out, json.Unmarshal(raw, &out)
}

func (s *stageRepo) press(hunk int, unstage bool) (review.StageUndo, error) {
	action := "stage"
	if unstage {
		action = "unstage"
	}
	return review.StageHunk(s.diff, s.stage, map[string]any{}, &s.whole, hunk, map[string]any{"session": "s", "window": "w", "action": action})
}

func (s *stageRepo) entry() string { return s.git("ls-files", "-s", "--", stageTestFile) }

func (s *stageRepo) want(staged map[int]bool) string {
	s.t.Helper()
	env := []string{"GIT_INDEX_FILE=" + filepath.Join(s.t.TempDir(), "index")}
	stageGit(s.t, s.root, env, "read-tree", "HEAD")
	var b strings.Builder
	for i, h := range s.hunks {
		if staged[i] {
			b.WriteString(h)
		}
	}
	if b.Len() > 0 {
		patch := filepath.Join(s.t.TempDir(), "patch")
		if err := os.WriteFile(patch, []byte(s.head+b.String()), 0o644); err != nil {
			s.t.Fatal(err)
		}
		stageGit(s.t, s.root, env, "apply", "--cached", "--whitespace=nowarn", patch)
	}
	return stageGit(s.t, s.root, env, "ls-files", "-s", "--", stageTestFile)
}

func (s *stageRepo) check(step string, staged map[int]bool) {
	s.t.Helper()
	if got, want := s.entry(), s.want(staged); got != want {
		s.t.Fatalf("%s: the index has %q, git apply --cached gives %q\ncalls:\n%s\nwhole:\n%s\ncached:\n%s\nunstaged:\n%s", step, got, want,
			strings.Join(s.calls, "\n"), s.git("diff", "HEAD"), s.git("diff", "--cached"), s.git("diff"))
	}
	files, err := s.diff(map[string]any{"index": review.IndexUnstaged})
	if err != nil {
		s.t.Fatal(err)
	}
	cached, err := s.diff(map[string]any{"index": review.IndexStaged})
	if err != nil {
		s.t.Fatal(err)
	}
	x := &review.Index{Unstaged: map[string]*review.File{}, Staged: map[string]*review.File{}}
	for i := range files {
		x.Unstaged[files[i].Path] = &files[i]
	}
	for i := range cached {
		x.Staged[cached[i].Path] = &cached[i]
	}
	for i, m := range x.Marks(&s.whole) {
		want := review.InWork
		if staged[i] {
			want = review.InIndex
		}
		if m != want {
			s.t.Fatalf("%s: hunk %d has mark %d, want %d\nwhole:\n%s\ncached:\n%s\nunstaged:\n%s", step, i, m, want,
				s.git("diff", "HEAD"), s.git("diff", "--cached"), s.git("diff"))
		}
	}
}

func stageLines(n int) []string {
	var out []string
	for i := 1; i <= n; i++ {
		out = append(out, "line "+strconv.Itoa(i))
	}
	return out
}

func stageSwap(lines []string, at, del int, add ...string) []string {
	return slices.Replace(slices.Clone(lines), at, at+del, add...)
}

func stageText(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

type stageCase struct{ name, base, work string }

func stageCases() []stageCase {
	base := stageLines(60)
	var cases []stageCase
	add := func(name string, work []string) {
		cases = append(cases, stageCase{name, stageText(base), stageText(work)})
	}
	for _, n := range []int{1, 2, 5} {
		s := strconv.Itoa(n)
		add("remove "+s, stageSwap(base, 20, n))
		add("replace "+s+" with 1", stageSwap(base, 20, n, "new"))
		add("replace "+s+" with 5", stageSwap(base, 20, n, "a", "b", "c", "d", "e"))
		add("remove "+s+" at the start", stageSwap(base, 0, n))
		add("remove "+s+" at the end", stageSwap(base, 60-n, n))
		add("replace "+s+" at the start", stageSwap(base, 0, n, "new"))
		add("replace "+s+" at the end", stageSwap(base, 60-n, n, "new"))
	}
	add("add only", stageSwap(base, 20, 0, "a", "b"))
	add("two runs of removed lines", stageSwap(stageSwap(base, 24, 3), 20, 2))
	add("two runs replaced", stageSwap(stageSwap(base, 24, 3, "n"), 20, 2, "a", "b", "c"))
	add("four runs in one hunk", stageSwap(stageSwap(stageSwap(stageSwap(base, 35, 2), 30, 1, "q"), 25, 0, "z"), 20, 3))
	add("three hunks", stageSwap(stageSwap(stageSwap(base, 50, 3), 30, 2, "x"), 10, 4))
	same := stageSwap(base, 20, 6, "same", "same", "same", "same", "same", "same")
	cases = append(
		cases,
		stageCase{"equal lines removed", stageText(same), stageText(stageSwap(same, 21, 2))},
		stageCase{"equal lines removed around a kept one", stageText(stageSwap(same, 23, 1, "kept")), stageText(stageSwap(stageSwap(same, 24, 2), 20, 3, "kept"))},
		stageCase{"no newline before", "a\nb\nc", "a\nx\n"},
		stageCase{"no newline after", "a\nb\nc\nd\n", "a\nd"},
		stageCase{"no newline on both sides", "a\nb\nc\nd", "a\nz"},
		stageCase{"append after no newline", "a\nb", "a\nb\nc"},
		stageCase{"all lines removed", "a\nb\nc\n", ""},
		stageCase{"all lines added", "", "a\nb\nc\n"},
	)
	return cases
}

// TestStageHunkStagesEachLine stages every hunk of each case, alone and
// after the others, and compares the index with what git apply --cached
// makes of the same hunk. An unstage and an undo must give the index back.
func TestStageHunkStagesEachLine(t *testing.T) {
	for _, c := range stageCases() {
		t.Run(c.name, func(t *testing.T) {
			s := newStageRepo(t, testutil.GitRepo(t), c.base, c.work)
			clean := s.entry()
			for i := range s.hunks {
				undo, err := s.press(i, false)
				if err != nil {
					t.Fatal(err)
				}
				s.check("stage", map[int]bool{i: true})
				if got := s.git("diff", "--cached", "--", stageTestFile); len(s.hunks) == 1 && got != s.git("diff", "HEAD", "--", stageTestFile) {
					t.Fatalf("git diff --cached is not the hunk:\n%s", got)
				}
				if rest := s.git("diff", "--", stageTestFile); (rest == "") != (len(s.hunks) == 1) {
					t.Fatalf("git diff is not the rest:\n%s", rest)
				}
				if _, err := s.stage(map[string]any{"action": "undo", "undo": undo}); err != nil {
					t.Fatal(err)
				}
				if got := s.entry(); got != clean {
					t.Fatalf("undo gives %q, want %q", got, clean)
				}
				if _, err := s.press(i, false); err != nil {
					t.Fatal(err)
				}
				if _, err := s.press(i, true); err != nil {
					t.Fatal(err)
				}
				s.check("unstage", nil)
				if got := s.entry(); got != clean {
					t.Fatalf("unstage gives %q, want %q", got, clean)
				}
			}
		})
	}
}

// TestStageHunkStagedInPart stages one line of each hunk alone, and then
// the hunk, or takes the hunk back out.
func TestStageHunkStagedInPart(t *testing.T) {
	for _, c := range stageCases() {
		t.Run(c.name, func(t *testing.T) {
			s := newStageRepo(t, testutil.GitRepo(t), c.base, c.work)
			for i := range s.whole.Hunks {
				h := &s.whole.Hunks[i]
				all := h.Changes()
				for _, line := range slices.Compact([]int{all[0], all[len(all)/2], all[len(all)-1]}) {
					for _, unstage := range []bool{false, true} {
						testutil.Git(t, s.root, "reset", "-q")
						if _, err := s.stage(map[string]any{"action": "stage", "path": stageTestFile, "hunk": h.Header, "lines": []int{line}}); err != nil {
							continue
						}
						if _, err := s.press(i, unstage); err != nil && !errors.Is(err, review.ErrNothingToStage) {
							t.Fatal(err)
						}
						s.check(fmt.Sprintf("line %d first, unstage %v", line, unstage), map[int]bool{i: !unstage})
					}
				}
			}
		})
	}
}

// TestStageHunkOfANewAndOfARemovedFile stages the one hunk of a file that
// the index does not have, and of one that the work tree does not have.
func TestStageHunkOfANewAndOfARemovedFile(t *testing.T) {
	for _, removed := range []bool{false, true} {
		root := testutil.GitRepo(t)
		s := &stageRepo{t: t, root: root}
		s.write("a\nb\n\nb\n")
		if removed {
			testutil.Git(t, root, "add", "-A")
			testutil.Git(t, root, "commit", "-q", "-m", "base")
			if err := os.Remove(filepath.Join(root, stageTestFile)); err != nil {
				t.Fatal(err)
			}
		}
		files, err := s.diff(map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		s.whole = files[0]
		clean := s.entry()
		if _, err := s.press(0, false); err != nil {
			t.Fatal(err)
		}
		if (s.entry() == "") != removed || s.git("status", "--porcelain") != map[bool]string{false: "A  list.txt\n", true: "D  list.txt\n"}[removed] {
			t.Fatalf("removed %v: stage gives %q", removed, s.git("status", "--porcelain"))
		}
		if _, err := s.press(0, true); err != nil {
			t.Fatal(err)
		}
		if got := s.entry(); got != clean {
			t.Fatalf("removed %v: unstage gives %q, want %q", removed, got, clean)
		}
	}
}

// TestStageHunkInPieces has one hunk that is two hunks of the unstaged diff,
// because the lines between its ends are staged. The second end must not
// stay behind, and one undo takes both back.
func TestStageHunkInPieces(t *testing.T) {
	base := stageLines(60)
	work := stageSwap(stageSwap(stageSwap(base, 28, 1, "last"), 25, 0, slices.Repeat([]string{"middle"}, 60)...), 20, 1, "first")
	s := newStageRepo(t, testutil.GitRepo(t), stageText(base), stageText(work))
	if len(s.hunks) != 1 {
		t.Fatalf("%d hunks, want 1", len(s.hunks))
	}
	h := &s.whole.Hunks[0]
	var middle []int
	for i, l := range h.Lines {
		if l.Text == "middle" {
			middle = append(middle, i)
		}
	}
	if _, err := s.stage(map[string]any{"action": "stage", "path": stageTestFile, "hunk": h.Header, "lines": middle}); err != nil {
		t.Fatal(err)
	}
	part := s.entry()
	undo, err := s.press(0, false)
	if err != nil {
		t.Fatal(err)
	}
	s.check("stage", map[int]bool{0: true})
	if _, err := s.stage(map[string]any{"action": "undo", "undo": undo}); err != nil {
		t.Fatal(err)
	}
	if got := s.entry(); got != part {
		t.Fatalf("undo gives %q, want %q", got, part)
	}
	n := 0
	fail := func(params map[string]any) (review.StageUndo, error) {
		if n++; n == 2 {
			return review.StageUndo{}, errors.New("no")
		}
		return s.stage(params)
	}
	if _, err := review.StageHunk(s.diff, fail, map[string]any{}, &s.whole, 0, map[string]any{"action": "stage"}); err == nil {
		t.Fatal("the second piece failed and no error came back")
	}
	if got := s.entry(); got != part {
		t.Fatalf("a failed stage left %q, want %q", got, part)
	}
}

// TestStageHunkChangedAfterItsStage stages a hunk, changes the same lines in
// the working file again, and stages the hunk that is there then.
func TestStageHunkChangedAfterItsStage(t *testing.T) {
	base := stageLines(30)
	root := testutil.GitRepo(t)
	s := newStageRepo(t, root, stageText(base), stageText(stageSwap(base, 10, 3, "one", "two")))
	if _, err := s.press(0, false); err != nil {
		t.Fatal(err)
	}
	for _, unstage := range []bool{false, true} {
		staged := s.entry()
		s.write(stageText(stageSwap(base, 10, 3, "three")))
		files, err := s.diff(map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		s.whole = files[0]
		if _, err := s.press(0, unstage); err != nil {
			t.Fatal(err)
		}
		if unstage {
			if out := s.git("diff", "--cached"); out != "" {
				t.Fatalf("unstage left:\n%s", out)
			}
		} else if out := s.git("diff"); out != "" || s.entry() == staged {
			t.Fatalf("stage left:\n%s", out)
		}
	}
}

// TestStageHunkAfterTheFileChanged stages and unstages a hunk that was read
// before the file changed. Lines that were not shown must not go in or out. A
// hunk that only moved is still the one that was shown.
func TestStageHunkAfterTheFileChanged(t *testing.T) {
	base := stageLines(40)
	shown := stageSwap(base, 19, 1, "shown")
	top := func(lines []string) []string { return append(slices.Repeat([]string{"top"}, 10), lines...) }
	for name, c := range map[string]struct {
		work []string
		ok   bool
	}{
		"other text":         {stageSwap(base, 19, 1, "unseen"), false},
		"a line more":        {stageSwap(shown, 21, 0, "unseen"), false},
		"another change":     {stageSwap(base, 21, 1, "unseen"), false},
		"moved":              {top(shown), true},
		"moved, and another": {top(stageSwap(shown, 9, 1, "unseen")), true},
	} {
		t.Run(name, func(t *testing.T) {
			s := newStageRepo(t, testutil.GitRepo(t), stageText(base), stageText(shown))
			clean := s.entry()
			s.write(stageText(c.work))
			_, err := s.press(0, false)
			if c.ok {
				if got := s.git("diff", "--cached", "-U0"); err != nil || !strings.Contains(got, "+shown") || strings.Contains(got, "unseen") || strings.Contains(got, "+top") {
					t.Fatalf("stage: %v\n%s", err, got)
				}
				return
			}
			if !errors.Is(err, review.ErrHunkChanged) || s.entry() != clean {
				t.Fatalf("stage: %v\n%s", err, s.git("diff", "--cached"))
			}
			s.git("add", stageTestFile)
			staged := s.entry()
			if _, err := s.press(0, true); !errors.Is(err, review.ErrHunkChanged) || s.entry() != staged {
				t.Fatalf("unstage: %v\n%s", err, s.git("diff", "--cached"))
			}
		})
	}
	s := newStageRepo(t, testutil.GitRepo(t), stageText(base), stageText(shown))
	clean := s.entry()
	late := func(params map[string]any) (review.StageUndo, error) {
		if params["action"] == "stage" {
			s.write(stageText(stageSwap(base, 19, 1, "unseen")))
		}
		return s.stage(params)
	}
	if _, err := review.StageHunk(s.diff, late, map[string]any{}, &s.whole, 0, map[string]any{"action": "stage"}); !errors.Is(err, review.ErrHunkChanged) || s.entry() != clean {
		t.Fatalf("a change between the read and the stage: %v\n%s", err, s.git("diff", "--cached"))
	}
}

// TestStageHunkAsGitAdd stages every hunk of a file that git add would write
// in another form than the bytes on the disk, or whose header is not UTF-8.
func TestStageHunkAsGitAdd(t *testing.T) {
	base := stageLines(40)
	for name, c := range map[string]struct{ attr, first, work, add string }{
		"ident":    {"ident", "$Id$", "$Id: 0123456789012345678901234567890123456789 $", "add"},
		"encoding": {"working-tree-encoding=ISO-8859-1", "first", "first", "caf\xe9"},
		"header":   {"-text", "caf\xe9", "caf\xe9", "add"},
	} {
		t.Run(name, func(t *testing.T) {
			root := testutil.GitRepo(t)
			if err := os.WriteFile(filepath.Join(root, ".gitattributes"), []byte("*.txt "+c.attr+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			for i := range base {
				base[i] = strconv.Itoa(i)
			}
			s := newStageRepo(t, root, stageText(stageSwap(base, 0, 0, c.first)), stageText(stageSwap(stageSwap(base, 30, 0, c.add), 0, 0, c.work)))
			for i := range s.hunks {
				if _, err := s.press(i, false); err != nil {
					t.Fatal(err)
				}
			}
			got := s.entry()
			s.git("add", stageTestFile)
			if want := s.entry(); len(s.hunks) != 1 || got != want {
				t.Fatalf("%d hunks give %q, git add gives %q", len(s.hunks), got, want)
			}
		})
	}
}

// TestStageHunkOfManyHunks has so many hunks that the diff with the wide
// context is over the cap of lines.
func TestStageHunkOfManyHunks(t *testing.T) {
	base := stageLines(9000)
	work := slices.Clone(base)
	for i := 30; i < len(work); i += 60 {
		work[i] = "changed"
	}
	s := newStageRepo(t, testutil.GitRepo(t), stageText(base), stageText(work))
	for _, unstage := range []bool{false, true} {
		if _, err := s.press(70, unstage); err != nil {
			t.Fatal(err)
		}
		s.check("press", map[int]bool{70: !unstage})
	}
}

// TestStageHunkOfATypeChange has a link that became a file. Its lines alone
// would leave the text of the file in the index as the target of a link.
func TestStageHunkOfATypeChange(t *testing.T) {
	root := testutil.GitRepo(t)
	path := filepath.Join(root, stageTestFile)
	if err := os.Symlink("target", path); err != nil {
		t.Skip(err)
	}
	testutil.Git(t, root, "add", "-A")
	testutil.Git(t, root, "commit", "-q", "-m", "link")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	s := &stageRepo{t: t, root: root}
	s.write("text\n")
	files, err := s.diff(map[string]any{})
	if err != nil || len(files) != 1 || len(files[0].Hunks) != 1 {
		t.Fatalf("%v %v", files, err)
	}
	s.whole = files[0]
	before := s.entry()
	if _, err := s.press(0, false); err == nil || s.entry() != before {
		t.Fatalf("stage: %v, the index has %q", err, s.entry())
	}
}

// TestStageHunkRandom stages and unstages random hunks of random edits, some
// of them staged in part first. TUIOS_STAGE_SEED is the first seed, and
// TUIOS_STAGE_RUNS sets how many run. In a file of only two different lines a
// diff can show a change so far from its place that no hunk is found for it.
// That stage must say so and leave the index alone.
func TestStageHunkRandom(t *testing.T) {
	first, runs := uint64(1), uint64(20)
	if v, err := strconv.ParseUint(os.Getenv("TUIOS_STAGE_SEED"), 10, 64); err == nil {
		first, runs = v, 1
	}
	if v, err := strconv.ParseUint(os.Getenv("TUIOS_STAGE_RUNS"), 10, 64); err == nil {
		runs = v
	}
	root := testutil.GitRepo(t)
	for seed := first; seed < first+runs; seed++ {
		t.Run(strconv.FormatUint(seed, 10), func(t *testing.T) { stageRandom(t, root, seed) })
	}
}

func stageRandom(t *testing.T, root string, seed uint64) {
	r := rand.New(rand.NewPCG(seed, 7))
	kinds := []int{2, 4, 12, 1000}[r.IntN(4)]
	t.Log("kinds", kinds)
	line := func() string {
		if n := r.IntN(kinds); n > 0 {
			return "word " + strconv.Itoa(n)
		}
		return ""
	}
	var base []string
	for range r.IntN(70) {
		base = append(base, line())
	}
	work := slices.Clone(base)
	for range 1 + r.IntN(8) {
		at := r.IntN(len(work) + 1)
		del := min(r.IntN(6), len(work)-at)
		var add []string
		for range r.IntN(5) {
			add = append(add, line())
		}
		work = slices.Replace(work, at, at+del, add...)
	}
	end := func(s string) string {
		if r.IntN(4) == 0 {
			return strings.TrimSuffix(s, "\n")
		}
		return s
	}
	s := newStageRepo(t, root, end(stageText(base)), end(stageText(work)))
	if len(s.hunks) == 0 {
		return
	}
	staged := map[int]bool{}
	for range 6 {
		i := r.IntN(len(s.hunks))
		if r.IntN(2) == 0 {
			params := map[string]any{"action": "stage", "path": stageTestFile}
			if staged[i] {
				params["action"] = "unstage"
			}
			if err := review.StageParams(s.diff, "s", "w", &s.whole, i, staged[i], params); err != nil {
				t.Fatal(err)
			}
			lines, ok := params["lines"].([]int)
			if !ok {
				files, err := s.diff(map[string]any{"index": map[bool]string{false: review.IndexUnstaged, true: review.IndexStaged}[staged[i]], "context": 20})
				if err != nil {
					t.Fatal(err)
				}
				lines = files[0].HunkByHeader(params["hunk"].(string)).Changes()
			}
			var some []int
			for _, l := range lines {
				if r.IntN(2) == 0 {
					some = append(some, l)
				}
			}
			params["lines"] = some
			if len(some) > 0 {
				_, _ = s.stage(params)
			}
			staged[i] = r.IntN(2) == 0
		} else {
			staged[i] = !staged[i]
		}
		before := s.entry()
		_, err := s.press(i, !staged[i])
		if err != nil && !errors.Is(err, review.ErrNothingToStage) {
			t.Fatal(err)
		}
		if err != nil && kinds == 2 && s.entry() == before && before != s.want(staged) {
			return
		}
		s.check(fmt.Sprintf("hunk %d staged %v", i, staged[i]), staged)
	}
}
