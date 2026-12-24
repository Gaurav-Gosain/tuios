package review

import (
	"context"
	"errors"
	"fmt"
	"hash/maphash"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

func manyLines(seed, n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "%d-%d\n", seed, i)
	}
	return b.String()
}

func unlikeFiles(n, lines int) ([]change, []side) {
	const texts = 8
	var old, now [texts][]byte
	for i := range texts {
		old[i], now[i] = []byte(manyLines(i, lines)), []byte(manyLines(1000+i, lines))
	}
	var changes []change
	var sides []side
	for i := range n {
		changes = append(changes, change{path: fmt.Sprintf("old%d.txt", i), oldOID: "1"}, change{path: fmt.Sprintf("new%d.txt", i), untracked: true})
		sides = append(sides, side{old: old[i%texts], oldOK: true}, side{new: now[i%texts], newOK: true})
	}
	return changes, sides
}

// TestRenamePairingKeepsToItsDeadline: comparing 64 deleted files of about
// 0.9 MB with 64 new ones ends soon after the time is up, with the deadline
// as its error.
func TestRenamePairingKeepsToItsDeadline(t *testing.T) {
	changes, sides := unlikeFiles(renamePairsMax, 90000)
	late, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := pairRenames(late, changes, sides); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("pairRenames past its deadline = %v, want the deadline", err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("pairRenames ran for %v with 100 ms to do it", took)
	}
}

// TestRenamePairingLeavesUnlikeFiles: no two files that share no line are
// paired.
func TestRenamePairingLeavesUnlikeFiles(t *testing.T) {
	changes, sides := unlikeFiles(renamePairsMax, 200)
	if err := pairRenames(t.Context(), changes, sides); err != nil {
		t.Fatal(err)
	}
	for i := range changes {
		if changes[i].oldPath != "" || sides[i].drop {
			t.Fatalf("%s was paired with %q, though no two files are alike", changes[i].path, changes[i].oldPath)
		}
	}
}

// TestReviewEndsAtItsDeadline: Build gives the deadline as its error when the
// time is up, and no diff.
func TestReviewEndsAtItsDeadline(t *testing.T) {
	repo := testutil.GitRepo(t)
	write(t, repo, "old.txt", manyLines(1, 100))
	commitAll(t, repo, "base")
	base, err := ResolveBase(ctx(t), repo, "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	late, cancel := context.WithCancel(t.Context())
	cancel()
	if d, err := Build(late, Options{Dir: repo, Base: base, Context: 3}); !errors.Is(err, context.Canceled) || d != nil {
		t.Errorf("Build with its time up = %v, %v, want no diff and the reason", d, err)
	}
}

// TestReviewSkipsAFileTooSlowToCompare: a file whose two sides take longer to
// compare than one file may is listed as skipped with the reason, the other
// files keep their hunks, and the next read takes the answer from the cache.
func TestReviewSkipsAFileTooSlowToCompare(t *testing.T) {
	repo := testutil.GitRepo(t)
	r := rand.New(rand.NewPCG(1, 2))
	text := func() string {
		var b strings.Builder
		for range 200000 {
			fmt.Fprintln(&b, r.IntN(50))
		}
		return b.String()
	}
	write(t, repo, "slow.txt", text())
	write(t, repo, "small.txt", "a\n")
	commitAll(t, repo, "base")
	write(t, repo, "slow.txt", text())
	write(t, repo, "small.txt", "b\n")
	old := testTime()
	if err := os.Chtimes(filepath.Join(repo, "slow.txt"), old, old); err != nil {
		t.Fatal(err)
	}
	e := NewEngine()
	e.limit.time = 50 * time.Millisecond
	for range 2 {
		d := buildUncommitted(t, repo, e)
		wantSkipped(t, d, "slow.txt", StatusModified, skipSlow)
		if f := fileOf(t, d, "small.txt"); f.Added != 1 {
			t.Errorf("small.txt = %+v, want its line", *f)
		}
	}
	if cf := e.file("slow.txt"); cf == nil || !cf.file.Skipped {
		t.Error("the answer for slow.txt is not cached, so each read compares it again")
	}
}

// TestReviewPairsAnEditedRename: a file moved and edited is still one rename,
// and one past the size limit for comparing pairs when its text is the same.
func TestReviewPairsAnEditedRename(t *testing.T) {
	repo := testutil.GitRepo(t)
	big := manyLines(7, 200000)
	write(t, repo, "a.txt", manyLines(1, 100))
	write(t, repo, "b.txt", manyLines(2, 100))
	write(t, repo, "big.txt", big)
	commitAll(t, repo, "base")
	for _, p := range []string{"a.txt", "b.txt", "big.txt"} {
		if err := os.Remove(filepath.Join(repo, p)); err != nil {
			t.Fatal(err)
		}
	}
	write(t, repo, "moved-a.txt", manyLines(1, 90)+manyLines(3, 10))
	write(t, repo, "moved-b.txt", manyLines(2, 95)+manyLines(4, 5))
	write(t, repo, "moved-big.txt", big)
	d := buildUncommitted(t, repo, nil)
	for old, now := range map[string]string{"a.txt": "moved-a.txt", "b.txt": "moved-b.txt", "big.txt": "moved-big.txt"} {
		if f := fileOf(t, d, now); f.Status != StatusRenamed || f.OldPath != old {
			t.Errorf("%s = %s from %q, want R from %s", now, f.Status, f.OldPath, old)
		}
	}
}

// TestSimilarityCountsSharedLines: the score is twice the lines two texts
// share over all their lines, and a score under the least asked for is not
// reported as one at or over it.
func TestSimilarityCountsSharedLines(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	seed := maphash.MakeSeed()
	text := func() []string {
		out := make([]string, 1+r.IntN(30))
		for i := range out {
			out[i] = fmt.Sprint(r.IntN(12))
		}
		return out
	}
	for range 2000 {
		a, b := text(), text()
		count := map[string]int{}
		for _, l := range a {
			count[l]++
		}
		common := 0
		for _, l := range b {
			if count[l] > 0 {
				count[l]--
				common++
			}
		}
		want := float64(2*common) / float64(len(a)+len(b))
		if min(len(a), len(b))*2 < max(len(a), len(b)) {
			want = 0
		}
		x := &renameText{text: []byte(strings.Join(a, "\n") + "\n")}
		y := &renameText{text: []byte(strings.Join(b, "\n") + "\n")}
		if got := similarity(seed, x, y, 0); got != want {
			t.Fatalf("similarity(%q, %q) = %v, want %v", a, b, got, want)
		}
		if got := similarity(seed, x, y, renameScoreMin); (got >= renameScoreMin) != (want >= renameScoreMin) {
			t.Fatalf("similarity(%q, %q) with a least = %v, want %v", a, b, got, want)
		}
	}
}

func TestEngineRenamePairingMatchesColdWithManyDeletedFiles(t *testing.T) {
	t.Run("over_64_deleted_files", func(t *testing.T) {
		repo := testutil.GitRepo(t)
		bodies := make([]string, 71)
		for i := range bodies {
			bodies[i] = manyLines(i+1, 20)
			write(t, repo, fmt.Sprintf("f%03d.txt", i), bodies[i])
		}
		commitAll(t, repo, "base")
		for i := range 70 {
			if err := os.Remove(filepath.Join(repo, fmt.Sprintf("f%03d.txt", i))); err != nil {
				t.Fatal(err)
			}
		}
		e := NewEngine()
		buildUncommitted(t, repo, e)
		if err := os.Remove(filepath.Join(repo, "f070.txt")); err != nil {
			t.Fatal(err)
		}
		write(t, repo, "moved.txt", bodies[70])
		warm := buildUncommitted(t, repo, e)
		cold := buildUncommitted(t, repo, NewEngine())
		sameDiff(t, warm, cold, true)
		if f := fileOf(t, warm, "moved.txt"); f.Status != StatusUntracked {
			t.Fatalf("moved.txt = %s from %q, want untracked", f.Status, f.OldPath)
		}
	})

	t.Run("64_text_and_one_binary_deleted", func(t *testing.T) {
		repo := testutil.GitRepo(t)
		bodies := make([]string, 64)
		for i := range bodies {
			bodies[i] = manyLines(i+1, 20)
			write(t, repo, fmt.Sprintf("f%03d.txt", i), bodies[i])
		}
		write(t, repo, "zz.bin", "bin\x00ary\n")
		commitAll(t, repo, "base")
		for i := range 64 {
			if err := os.Remove(filepath.Join(repo, fmt.Sprintf("f%03d.txt", i))); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Remove(filepath.Join(repo, "zz.bin")); err != nil {
			t.Fatal(err)
		}
		e := NewEngine()
		buildUncommitted(t, repo, e)
		write(t, repo, "moved.txt", bodies[0])
		warm := buildUncommitted(t, repo, e)
		cold := buildUncommitted(t, repo, NewEngine())
		sameDiff(t, warm, cold, true)
		if f := fileOf(t, warm, "moved.txt"); f.Status != StatusRenamed || f.OldPath != "f000.txt" {
			t.Fatalf("moved.txt = %s from %q, want R from f000.txt", f.Status, f.OldPath)
		}
	})

	t.Run("63_cached_plus_text_and_binary_uncached", func(t *testing.T) {
		repo := testutil.GitRepo(t)
		bodies := make([]string, 64)
		for i := range bodies {
			bodies[i] = manyLines(i+1, 20)
			write(t, repo, fmt.Sprintf("f%03d.txt", i), bodies[i])
		}
		write(t, repo, "zz.bin", "bin\x00ary\n")
		commitAll(t, repo, "base")
		for i := range 63 {
			if err := os.Remove(filepath.Join(repo, fmt.Sprintf("f%03d.txt", i))); err != nil {
				t.Fatal(err)
			}
		}
		e := NewEngine()
		buildUncommitted(t, repo, e)
		if err := os.Remove(filepath.Join(repo, "f063.txt")); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(filepath.Join(repo, "zz.bin")); err != nil {
			t.Fatal(err)
		}
		write(t, repo, "moved.txt", bodies[0])
		warm := buildUncommitted(t, repo, e)
		cold := buildUncommitted(t, repo, NewEngine())
		sameDiff(t, warm, cold, true)
		if f := fileOf(t, warm, "moved.txt"); f.Status != StatusRenamed || f.OldPath != "f000.txt" {
			t.Fatalf("moved.txt = %s from %q, want R from f000.txt", f.Status, f.OldPath)
		}
	})

	t.Run("65_untracked_with_two_binary", func(t *testing.T) {
		repo := testutil.GitRepo(t)
		body0 := manyLines(1, 20)
		write(t, repo, "f000.txt", body0)
		write(t, repo, "f001.txt", manyLines(2, 20))
		commitAll(t, repo, "base")
		if err := os.Remove(filepath.Join(repo, "f000.txt")); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(filepath.Join(repo, "f001.txt")); err != nil {
			t.Fatal(err)
		}
		e := NewEngine()
		buildUncommitted(t, repo, e)
		write(t, repo, "moved.txt", body0)
		for i := range 62 {
			write(t, repo, fmt.Sprintf("u%03d.txt", i), manyLines(100+i, 20))
		}
		write(t, repo, "ub0.bin", "bin\x000\n")
		write(t, repo, "ub1.bin", "bin\x001\n")
		warm := buildUncommitted(t, repo, e)
		cold := buildUncommitted(t, repo, NewEngine())
		sameDiff(t, warm, cold, true)
		if f := fileOf(t, warm, "moved.txt"); f.Status != StatusRenamed || f.OldPath != "f000.txt" {
			t.Fatalf("moved.txt = %s from %q, want R from f000.txt", f.Status, f.OldPath)
		}
	})
}
