package worktree

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

func listedTurns(t *testing.T, dir, root string, limit int) []Checkpoint {
	t.Helper()
	all, err := ListCheckpoints(t.Context(), dir, "")
	if err != nil {
		t.Fatal(err)
	}
	var turns []Checkpoint
	for _, cp := range all {
		if cp.Kind == CheckpointTurn && cp.Worktree == root {
			turns = append(turns, cp)
		}
	}
	slices.SortStableFunc(turns, func(a, b Checkpoint) int { return int(a.At - b.At) })
	if len(turns) > limit {
		turns = turns[len(turns)-limit:]
	}
	slices.SortFunc(turns, compareCheckpoints)
	return turns
}

func sameTurns(t *testing.T, x *CheckpointIndex, dir, root string, limit int, when string) int {
	t.Helper()
	want := listedTurns(t, dir, root, limit)
	got, err := x.Turns(t.Context(), dir, func(r string) bool { return r == root }, limit)
	if err != nil {
		t.Fatalf("%s: %v", when, err)
	}
	if len(got)+len(want) > 0 && !reflect.DeepEqual(got, want) {
		t.Fatalf("%s: the index gives\n%+v\ngit gives\n%+v", when, got, want)
	}
	return len(want)
}

// TestCheckpointIndexAgreesWithGit: whatever saves, prunes, packs, archives,
// migrates and removes checkpoints between two calls, the index gives the turns
// that a full read by git gives.
func TestCheckpointIndexAgreesWithGit(t *testing.T) {
	repo := testutil.GitRepo(t)
	other := filepath.Join(t.TempDir(), "other")
	if _, err := Add(repo, other, "other", "main"); err != nil {
		t.Fatal(err)
	}
	roots := []string{repo, other}
	rng := rand.New(rand.NewPCG(7, 11))
	var x CheckpointIndex
	seen := 0
	policy := CheckpointRetention{Days: 36500, Limit: 1 << 20}
	for step := range 120 {
		root := roots[rng.IntN(2)]
		pane := fmt.Sprintf("pane-%d", rng.IntN(5))
		what := "save"
		switch k := rng.IntN(14); {
		case k < 6:
			if err := os.WriteFile(filepath.Join(root, "f.txt"), []byte(fmt.Sprint("step ", step)), 0o600); err != nil {
				t.Fatal(err)
			}
			kind := CheckpointTurn
			if k == 0 {
				kind = CheckpointSafety
			}
			at := time.Unix(1_700_000_000+int64(rng.IntN(40)), 5)
			if _, _, err := SaveCheckpoint(t.Context(), root, CheckpointMeta{Kind: kind, Pane: pane, Session: "s: t", Turn: uint64(step), State: "done", Label: "Worktree: " + other, At: at}, 4); err != nil {
				t.Fatal(err)
			}
		case k < 8:
			what = "pack"
			testutil.Git(t, repo, "pack-refs", "--all")
		case k < 9:
			what = "delete"
			list, err := ListCheckpoints(t.Context(), repo, pane)
			if err != nil {
				t.Fatal(err)
			}
			if err := DeleteCheckpoints(t.Context(), repo, list[:min(1, len(list))]); err != nil {
				t.Fatal(err)
			}
		case k < 11:
			what = "archive"
			before, err := ListCheckpoints(t.Context(), repo, pane)
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := new(CheckpointIndex).Archive(t.Context(), repo, pane, nil, policy, time.Now()); err != nil {
				t.Fatal(err)
			}
			if len(before) > 0 && rng.IntN(2) == 0 {
				what = "interrupted archive"
				cp := before[rng.IntN(len(before))]
				if cp.Ref != archiveRef(pane) {
					testutil.Git(t, repo, "update-ref", cp.Ref, cp.Commit)
				}
			}
		case k < 12:
			what = "older daemon"
			if ref := CheckpointRefPrefix + pane + "/1"; testutil.Git(t, repo, "for-each-ref", ref) == "" {
				msg := checkpointMessage(1, root, CheckpointMeta{Pane: pane, Kind: CheckpointTurn, Turn: uint64(step), At: time.Unix(1_700_000_020, 0)})
				testutil.Git(t, repo, "update-ref", ref, testutil.Git(t, repo, "commit-tree", "HEAD^{tree}", "-m", msg))
			}
		default:
			what = "migrate"
			plan, err := PlanCheckpointMigration(t.Context(), repo, map[string]bool{pane: true})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := plan.Apply(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		for _, r := range roots {
			for _, limit := range []int{3, 64} {
				seen += sameTurns(t, &x, roots[step%2], r, limit, fmt.Sprintf("step %d, %s, %s, limit %d", step, what, filepath.Base(r), limit))
			}
		}
	}
	if seen < 200 {
		t.Fatalf("only %d checkpoints were compared", seen)
	}

	before := listedTurns(t, repo, repo, 64)
	want := 0
	all, _ := ListCheckpoints(t.Context(), repo, "")
	for _, cp := range all {
		if cp.Worktree == other {
			want++
		}
	}
	n, err := x.DeleteOf(t.Context(), repo, other)
	if err != nil || n != want || n == 0 {
		t.Fatalf("DeleteOf = %d, %v, want %d", n, err, want)
	}
	left, _ := ListCheckpoints(t.Context(), repo, "")
	if len(left) != len(all)-want || !reflect.DeepEqual(listedTurns(t, repo, repo, 64), before) {
		t.Fatalf("DeleteOf left %d of %d checkpoints", len(left), len(all))
	}
	sameTurns(t, &x, repo, repo, 64, "after DeleteOf")
}

// TestCheckpointIndexKeepsACommitThatTwoPanesHave: a ref of one pane on the
// archived commit of another counts for both, as git lists it.
func TestCheckpointIndexKeepsACommitThatTwoPanesHave(t *testing.T) {
	repo := testutil.GitRepo(t)
	cp, _, err := SaveCheckpoint(t.Context(), repo, CheckpointMeta{Pane: "one", Kind: CheckpointTurn}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if n, _, err := new(CheckpointIndex).Archive(t.Context(), repo, "one", nil, archiveDefaults, time.Now()); err != nil || n != 1 {
		t.Fatalf("moved %d, %v", n, err)
	}
	testutil.Git(t, repo, "update-ref", CheckpointRefPrefix+"two/1", cp.Commit)
	var x CheckpointIndex
	if n := sameTurns(t, &x, repo, repo, 64, "two panes"); n != 2 {
		t.Fatalf("git gives %d turns, want 2", n)
	}
}

// TestCheckpointIndexReadsACommitOnce: a second call reads no checkpoint again,
// and a call that was stopped is not taken for a repository without any.
func TestCheckpointIndexReadsACommitOnce(t *testing.T) {
	repo := testutil.GitRepo(t)
	for i := range 3 {
		if _, _, err := SaveCheckpoint(t.Context(), repo, CheckpointMeta{Pane: fmt.Sprint("p", i), Kind: CheckpointTurn}, 0); err != nil {
			t.Fatal(err)
		}
	}
	var x CheckpointIndex
	mine := func(r string) bool { return r == repo }
	stopped, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := x.Turns(stopped, repo, mine, 64); err == nil {
		t.Fatalf("a stopped call gave %d turns and no error", len(got))
	}
	if got, err := x.Turns(t.Context(), repo, mine, 64); err != nil || len(got) != 3 {
		t.Fatalf("Turns = %d, %v, want 3", len(got), err)
	}
	list, err := x.list(t.Context(), repo)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	for i := range list {
		list[i].Worktree = ""
	}
	if err := x.learn(t.Context(), repo, list); err != nil || len(list) != 3 || list[0].Worktree != repo {
		t.Fatalf("without git the index knows %+v, %v, want 3 checkpoints from memory", list, err)
	}
}

// BenchmarkTurnsOfAWorktree finds the turns of one work tree in a repository
// that holds the checkpoints of 5000 panes, by a full read and by the index.
func BenchmarkTurnsOfAWorktree(b *testing.B) {
	repo := b.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"hash-object", "-w", "--stdin"}} {
		if _, err := runStdin(b.Context(), repo, nil, "x", args...); err != nil {
			b.Fatal(err)
		}
	}
	cp, _, err := SaveCheckpoint(b.Context(), repo, CheckpointMeta{Pane: "p0"}, 0)
	if err != nil {
		b.Fatal(err)
	}
	for i := range 5000 {
		dir := filepath.Join(repo, ".git", filepath.FromSlash(CheckpointRefPrefix), fmt.Sprint("pane-", i))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "1"), []byte(cp.Commit+"\n"), 0o600); err != nil {
			b.Fatal(err)
		}
	}
	b.Run("git", func(b *testing.B) {
		for b.Loop() {
			if _, err := ListCheckpoints(b.Context(), repo, ""); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("index", func(b *testing.B) {
		var x CheckpointIndex
		for b.Loop() {
			if _, err := x.Turns(b.Context(), repo, func(string) bool { return true }, 64); err != nil {
				b.Fatal(err)
			}
		}
	})
}
