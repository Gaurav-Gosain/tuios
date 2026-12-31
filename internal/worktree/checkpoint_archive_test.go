package worktree

import (
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

var archiveDefaults = CheckpointRetention{Days: 30, Limit: 2000}

func saveForArchive(t *testing.T, repo, pane string) Checkpoint {
	t.Helper()
	cp, saved, err := SaveCheckpoint(t.Context(), repo, CheckpointMeta{Pane: pane, Kind: CheckpointSafety, Label: "saved"}, 50)
	if err != nil || !saved {
		t.Fatalf("save: %v %v", saved, err)
	}
	return cp
}

func TestArchivePreservesLabelEncoding(t *testing.T) {
	repo := testutil.GitRepo(t)
	testutil.Git(t, repo, "config", "i18n.logOutputEncoding", "ISO-8859-1")
	cp, _, err := SaveCheckpoint(t.Context(), repo, CheckpointMeta{Pane: "pane", Label: "café"}, 50)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := PlanCheckpointMigration(t.Context(), repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plan.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	list, err := ListCheckpoints(t.Context(), repo, "pane")
	if err != nil || len(list) != 1 || list[0].Label != cp.Label {
		t.Fatalf("expected %q after migration, got %+v %v", cp.Label, list, err)
	}
}

func TestArchiveRepository(t *testing.T) {
	for _, kind := range []string{"git", "linked", "shallow", "reftable", "jj"} {
		t.Run(kind, func(t *testing.T) {
			repo := testutil.GitRepo(t)
			dir := repo
			switch kind {
			case "linked":
				dir = filepath.Join(t.TempDir(), "linked")
				testutil.Git(t, repo, "worktree", "add", "-q", "--detach", dir)
			case "shallow":
				dir = filepath.Join(t.TempDir(), "shallow")
				testutil.Git(t, repo, "clone", "-q", "--depth=1", "file://"+repo, dir)
				if testutil.Git(t, dir, "rev-parse", "--is-shallow-repository") != "true" {
					t.Fatal("expected a shallow clone")
				}
				repo = dir
			case "reftable":
				if out, err := exec.Command("git", "-C", repo, "refs", "migrate", "--ref-format=reftable").CombinedOutput(); err != nil {
					t.Skipf("git refs migrate: %s", out)
				}
			case "jj":
				if _, err := exec.LookPath("jj"); err != nil {
					t.Skip("jj is not installed")
				}
				t.Setenv("JJ_CONFIG", t.TempDir())
				dir = t.TempDir()
				repo = dir
				if out, err := exec.Command("jj", "git", "init", "--no-colocate", dir).CombinedOutput(); err != nil {
					t.Fatalf("jj git init: %v %s", err, out)
				}
				if err := os.WriteFile(filepath.Join(dir, "README"), []byte("jj workspace"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			cp := saveForArchive(t, dir, "old")
			open := saveForArchive(t, dir, "open")
			n, _, err := new(CheckpointIndex).Archive(t.Context(), repo, "", map[string]bool{"open": true}, archiveDefaults, time.Now().Add(15*24*time.Hour))
			if err != nil || n != 1 {
				t.Fatalf("move: %d %v", n, err)
			}
			if kind != "jj" {
				if refs := testutil.Git(t, repo, "for-each-ref", "--format=%(refname)", CheckpointRefPrefix); refs != open.Ref {
					t.Fatal(refs)
				}
				testutil.Git(t, repo, "gc", "--prune=now")
			}
			list, err := ListCheckpoints(t.Context(), repo, "old")
			cp.Ref = archiveRef(cp.Pane)
			if err != nil || len(list) != 1 || list[0].Commit != cp.Commit || list[0].Tree != cp.Tree || list[0].Kind != CheckpointSafety || list[0].Label != "saved" || list[0].Ref != cp.Ref {
				t.Fatalf("read: %+v %v", list, err)
			}
			next := saveForArchive(t, dir, "old")
			if next.N != 2 {
				t.Fatalf("next: %+v", next)
			}
			if err := DeleteCheckpoints(t.Context(), dir, []Checkpoint{cp, next}); err != nil {
				t.Fatal(err)
			}
			all, err := ListCheckpoints(t.Context(), repo, "")
			if err != nil || len(all) != 1 || all[0].Commit != open.Commit {
				t.Fatalf("left: %+v %v", all, err)
			}
		})
	}
}

func TestArchiveInterrupted(t *testing.T) {
	repo := testutil.GitRepo(t)
	cp := saveForArchive(t, repo, "a")
	lock := filepath.Join(repo, ".git", "packed-refs.lock")
	if err := os.WriteFile(lock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := new(CheckpointIndex).Archive(t.Context(), repo, "a", nil, archiveDefaults, time.Now()); err == nil {
		t.Fatal("delete succeeded with locked ref")
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if got := testutil.Git(t, repo, "rev-parse", archiveRef("a")+"^"); got != cp.Commit {
		t.Fatal(got)
	}
	list, err := ListCheckpoints(t.Context(), repo, "a")
	if err != nil || len(list) != 1 || list[0].Commit != cp.Commit {
		t.Fatalf("overlap: %+v %v", list, err)
	}
	if _, _, err := new(CheckpointIndex).Archive(t.Context(), repo, "", nil, archiveDefaults, time.Now().Add(15*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got := testutil.Git(t, repo, "for-each-ref", "--format=%(refname)", CheckpointRefPrefix); got != "" {
		t.Fatal(got)
	}
}

func TestArchiveConcurrent(t *testing.T) {
	repo := testutil.GitRepo(t)
	panes := []string{"a", "q"}
	if archiveRef(panes[0]) != archiveRef(panes[1]) {
		t.Fatal("test needs two writers to the same ref")
	}
	for _, pane := range panes {
		saveForArchive(t, repo, pane)
	}
	var wg sync.WaitGroup
	for _, pane := range panes {
		wg.Go(func() {
			for range 4 {
				if _, _, err := new(CheckpointIndex).Archive(t.Context(), repo, pane, nil, archiveDefaults, time.Now()); err == nil {
					return
				}
			}
			t.Errorf("could not move %s", pane)
		})
	}
	wg.Wait()
	list, err := ListCheckpoints(t.Context(), repo, "")
	if err != nil || len(list) != 2 || list[0].Ref != list[1].Ref {
		t.Fatalf("lost a checkpoint: %+v %v", list, err)
	}
}

func TestArchiveRetention(t *testing.T) {
	repo := testutil.GitRepo(t)
	now := time.Now()
	for _, p := range []string{"a", "b", "c"} {
		saveForArchive(t, repo, p)
	}
	for _, tc := range []struct{ day, moved, expired int }{{0, 3, 0}, {6, 0, 0}, {7, 0, 1}, {30, 0, 1}} {
		n, drop, err := new(CheckpointIndex).Archive(t.Context(), repo, "", map[string]bool{"c": tc.day > 0}, CheckpointRetention{Days: 30, Limit: 1}, now.AddDate(0, 0, 15+tc.day))
		if n != tc.moved || drop != tc.expired || err != nil {
			t.Fatalf("day %d: %d %d %v", tc.day, n, drop, err)
		}
	}
	left, err := ListCheckpoints(t.Context(), repo, "")
	if err != nil || len(left) != 1 || left[0].Pane != "c" {
		t.Fatalf("live: %+v %v", left, err)
	}
}

func TestArchiveReadOnly(t *testing.T) {
	repo := testutil.GitRepo(t)
	cp := saveForArchive(t, repo, "old")
	refs := filepath.Join(repo, ".git", "refs", "tuios")
	if err := os.Chmod(refs, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(refs, 0o755)
	if err := os.Mkdir(filepath.Join(refs, "probe"), 0o755); err == nil {
		t.Skip("permissions do not restrict this user")
	}
	if _, _, err := new(CheckpointIndex).Archive(t.Context(), repo, "", nil, archiveDefaults, time.Now().Add(15*24*time.Hour)); err == nil {
		t.Fatal("unexpected write")
	}
	list, err := ListCheckpoints(t.Context(), repo, "")
	if err != nil || len(list) != 1 || list[0].Commit != cp.Commit {
		t.Fatalf("read: %+v %v", list, err)
	}
}

func TestArchiveLeavesUnknownRefsAlone(t *testing.T) {
	repo := testutil.GitRepo(t)
	foreign := CheckpointRefPrefix + "unknown/1"
	testutil.Git(t, repo, "update-ref", foreign, "HEAD")
	if _, _, err := new(CheckpointIndex).Archive(t.Context(), repo, "", nil, archiveDefaults, time.Now().Add(15*24*time.Hour)); err == nil {
		t.Fatal("migrated an unrelated commit")
	}
	if got := testutil.Git(t, repo, "for-each-ref", "--format=%(refname)", "refs/tuios/"); got != foreign {
		t.Fatal(got)
	}
}

func TestArchiveRestoreAndRedo(t *testing.T) {
	repo := testutil.GitRepo(t)
	cp := saveForArchive(t, repo, "work")
	if _, _, err := new(CheckpointIndex).Archive(t.Context(), repo, "work", nil, archiveDefaults, time.Now()); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(repo, "README")
	if err := os.WriteFile(path, []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	undo := saveForArchive(t, repo, "work")
	list, err := ListCheckpoints(t.Context(), repo, "work")
	if err != nil || len(list) != 2 || list[0].Commit != cp.Commit || list[1].N != 2 {
		t.Fatalf("list: %+v %v", list, err)
	}
	base, _, err := CheckpointBase(t.Context(), repo, list, undo)
	if err != nil || base != cp.Tree {
		t.Fatalf("diff base %q: %v", base, err)
	}
	for _, step := range []struct{ from, to, want string }{{undo.Tree, list[0].Tree, "hello\n"}, {list[0].Tree, undo.Tree, "changed"}} {
		if _, err := RestoreTree(t.Context(), repo, step.from, step.to); err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != step.want {
			t.Fatalf("restore: %q %v", got, err)
		}
	}
}

func TestArchiveInactiveGroups(t *testing.T) {
	repo := testutil.GitRepo(t)
	now := time.Now()
	cutoff := now.Add(-14 * 24 * time.Hour)
	old := cutoff.Add(-time.Nanosecond)
	for pane, dates := range map[string][]time.Time{
		"old":      {old, old},
		"boundary": {cutoff},
		"active":   {old},
		"mixed":    {old, now},
		"skew":     {now, old},
	} {
		for _, at := range dates {
			if _, saved, err := SaveCheckpoint(t.Context(), repo, CheckpointMeta{Pane: pane, At: at, Kind: CheckpointSafety}, 50); err != nil || !saved {
				t.Fatalf("save %s: %v %v", pane, saved, err)
			}
		}
	}
	n, expired, err := new(CheckpointIndex).Archive(t.Context(), repo, "", map[string]bool{"active": true}, archiveDefaults, now)
	if err != nil || n != 2 || expired != 0 {
		t.Fatalf("move: %d expired: %d error: %v", n, expired, err)
	}
	all, err := ListCheckpoints(t.Context(), repo, "")
	if err != nil || len(all) != 8 {
		t.Fatalf("after move: %+v %v", all, err)
	}
	for _, cp := range all {
		if (cp.Ref == archiveRef(cp.Pane)) != (cp.Pane == "old") {
			t.Fatalf("wrong group: %+v", cp)
		}
	}
}

// TestArchiveMovesTheSameGroupsFromMemory: an index that comes back moves the
// groups that a full read by git finds settled, whatever was saved, packed and
// moved in between.
func TestArchiveMovesTheSameGroupsFromMemory(t *testing.T) {
	repo := testutil.GitRepo(t)
	rng := rand.New(rand.NewPCG(3, 5))
	now := time.Now()
	cutoff := now.Add(-14 * 24 * time.Hour)
	live := map[string]bool{"pane-0": true}
	var x CheckpointIndex
	moves := 0
	for step := range 90 {
		pane := fmt.Sprintf("pane-%d", rng.IntN(12))
		at := cutoff.Add(-time.Duration(1+rng.IntN(1000)) * time.Hour)
		if rng.IntN(12) == 0 {
			at = cutoff.Add(time.Duration(rng.IntN(300)) * time.Hour)
		}
		if _, _, err := SaveCheckpoint(t.Context(), repo, CheckpointMeta{Pane: pane, At: at}, 50); err != nil {
			t.Fatal(err)
		}
		if rng.IntN(4) == 0 {
			testutil.Git(t, repo, "pack-refs", "--all")
		}
		if rng.IntN(3) > 0 {
			continue
		}
		before, err := ListCheckpoints(t.Context(), repo, "")
		if err != nil {
			t.Fatal(err)
		}
		kept := map[string]bool{"pane-0": true}
		for _, cp := range before {
			if cp.Ref != archiveRef(cp.Pane) && cp.At >= cutoff.UnixNano() {
				kept[cp.Pane] = true
			}
		}
		want := 0
		for _, cp := range before {
			if cp.Ref != archiveRef(cp.Pane) && !kept[cp.Pane] {
				want++
			}
		}
		n, _, err := x.Archive(t.Context(), repo, "", live, CheckpointRetention{Days: 36500, Limit: 1 << 20}, now)
		if err != nil || n != want {
			t.Fatalf("step %d: moved %d, %v, want %d", step, n, err, want)
		}
		moves += n
		after, err := ListCheckpoints(t.Context(), repo, "")
		if err != nil || len(after) != len(before) {
			t.Fatalf("step %d: %d checkpoints of %d are left, %v", step, len(after), len(before), err)
		}
		for _, cp := range after {
			if cp.Ref != archiveRef(cp.Pane) && !kept[cp.Pane] {
				t.Fatalf("step %d: %s was not moved", step, cp.Ref)
			}
		}
	}
	if moves < 10 {
		t.Fatalf("only %d checkpoints were moved", moves)
	}
}

// TestArchiveMovesWholeGroupsInBatches: two groups that do not fit in one
// batch are moved by two calls.
func TestArchiveMovesWholeGroupsInBatches(t *testing.T) {
	repo := testutil.GitRepo(t)
	now := time.Now()
	for i := 1; i <= 100; i++ {
		for _, pane := range []string{"a", "b"} {
			msg := checkpointMessage(i, repo, CheckpointMeta{Pane: pane, At: now.Add(-15 * 24 * time.Hour)})
			oid := testutil.Git(t, repo, "commit-tree", "HEAD^{tree}", "-m", msg)
			testutil.Git(t, repo, "update-ref", CheckpointRefPrefix+pane+"/"+strconv.Itoa(i), oid)
		}
	}
	var x CheckpointIndex
	for _, want := range []int{archiveBatch, 200 - archiveBatch, 0} {
		if n, _, err := x.Archive(t.Context(), repo, "", nil, archiveDefaults, now); err != nil || n != want {
			t.Fatalf("moved %d, %v, want %d", n, err, want)
		}
	}
}

// TestArchiveReadsNoRecentGroupAgain: once the groups with a recent
// checkpoint are known, git only lists the refs.
func TestArchiveReadsNoRecentGroupAgain(t *testing.T) {
	repo := testutil.GitRepo(t)
	now := time.Now()
	for i := range 3 {
		saveForArchive(t, repo, fmt.Sprint("p", i))
	}
	var x CheckpointIndex
	names, err := x.list(t.Context(), repo)
	if err != nil {
		t.Fatal(err)
	}
	var script strings.Builder
	script.WriteString("#!/bin/sh\ncase \"$*\" in *for-each-ref*) ;; *config*) exit 0 ;; *) exit 1 ;; esac\n")
	for _, cp := range names {
		script.WriteString("echo " + cp.Commit + " " + cp.Ref + "\n")
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script.String()), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	plan, err := x.archiveCandidates(t.Context(), repo, "", nil, now, archiveBatch)
	if err != nil || len(plan.entries) != 0 {
		t.Fatalf("the plan is %+v, %v, want nothing from memory", plan, err)
	}
}

// TestMigrationWritesEachIndexOnce: the bulk move writes one commit for each
// index. A save that arrives after the preview stops only the indexes that
// are not written yet, and a second run moves the rest.
func TestMigrationWritesEachIndexOnce(t *testing.T) {
	repo := testutil.GitRepo(t)
	const panes = 2 * archiveBatch
	at := time.Now().Add(-time.Hour)
	seed := func(tx *strings.Builder, pane string, n int) {
		msg := checkpointMessage(n, repo, CheckpointMeta{Pane: pane, At: at}) + "\n"
		fmt.Fprintf(tx, "commit %s%s/%d\ncommitter tuios <> %d +0000\ndata %d\n%s\n", CheckpointRefPrefix, pane, n, at.Unix(), len(msg), msg)
	}
	load := func(tx *strings.Builder) {
		t.Helper()
		if _, err := runStdin(t.Context(), repo, nil, tx.String(), "fast-import", "--quiet"); err != nil {
			t.Fatal(err)
		}
	}
	commits := func() int {
		return strings.Count(testutil.Git(t, repo, "cat-file", "--batch-all-objects", "--batch-check=%(objecttype)"), "commit")
	}
	var all, late strings.Builder
	last := ""
	for i := range panes {
		pane := fmt.Sprint("p", i)
		seed(&all, pane, 1)
		seed(&all, pane, 2)
		if archiveRef(pane) == archivePrefix+"f" {
			last = pane
		}
	}
	load(&all)
	plan, err := PlanCheckpointMigration(t.Context(), repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	seed(&late, last, 3)
	load(&late)
	before := commits()
	first, err := plan.Apply(t.Context())
	if err == nil || first == 0 || first >= 2*panes {
		t.Fatalf("moved %d of %d beside a late save, %v", first, 2*panes, err)
	}
	if plan, err = PlanCheckpointMigration(t.Context(), repo, nil); err != nil {
		t.Fatal(err)
	}
	if n, _ := plan.Counts(); n != 2*panes+1-first {
		t.Fatalf("%d checkpoints are left after %d", n, first)
	}
	if n, err := plan.Apply(t.Context()); err != nil || n != 2*panes+1-first {
		t.Fatalf("the second run moved %d, %v", n, err)
	}
	if n := commits() - before; n > 17 {
		t.Fatalf("%d commits were written for 16 indexes", n)
	}
	list, err := ListCheckpoints(t.Context(), repo, "")
	if err != nil || len(list) != 2*panes+1 {
		t.Fatalf("%d checkpoints are listed, %v", len(list), err)
	}
	for _, cp := range list {
		if cp.Ref != archiveRef(cp.Pane) {
			t.Fatalf("%s is outside its index", cp.Ref)
		}
	}
}

func TestArchivePreviewConcurrentSave(t *testing.T) {
	repo := testutil.GitRepo(t)
	cp := saveForArchive(t, repo, "sleeping")
	plan, err := PlanCheckpointMigration(t.Context(), repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	next := saveForArchive(t, repo, "sleeping")
	if n, err := plan.Apply(t.Context()); err == nil || n != 0 {
		t.Fatalf("stale preview moved %d: %v", n, err)
	}
	if got := testutil.Git(t, repo, "for-each-ref", "--format=%(refname)", "refs/tuios/"); got != cp.Ref+"\n"+next.Ref {
		t.Fatalf("refs after concurrent save: %s", got)
	}
}

func TestArchiveGroupAcrossBatches(t *testing.T) {
	repo := testutil.GitRepo(t)
	now := time.Now()
	old := now.Add(-15 * 24 * time.Hour)
	seed := func(pane string, n int, at time.Time) {
		msg := checkpointMessage(n, repo, CheckpointMeta{Pane: pane, At: at})
		oid := testutil.Git(t, repo, "commit-tree", "HEAD^{tree}", "-m", msg)
		testutil.Git(t, repo, "update-ref", CheckpointRefPrefix+pane+"/"+strconv.Itoa(n), oid)
	}
	for i := 1; i <= archiveBatch; i++ {
		seed("mixed", i, old)
	}
	seed("mixed", 999, now)
	seed("older", 1, old)
	seed("unknown", 1, time.Time{})
	n, _, err := new(CheckpointIndex).Archive(t.Context(), repo, "", nil, archiveDefaults, now)
	if err != nil || n != 1 {
		t.Fatalf("move: %d %v", n, err)
	}
	if got := testutil.Git(t, repo, "for-each-ref", "--format=%(refname)", archivePrefix); got != archiveRef("older") {
		t.Fatalf("wrong group moved: %s", got)
	}
	plan, err := PlanCheckpointMigration(t.Context(), repo, map[string]bool{"unknown": true})
	if err != nil {
		t.Fatal(err)
	}
	if n, panes := plan.Counts(); n != archiveBatch+1 || panes != 1 {
		t.Fatalf("preview: %d refs, %d panes", n, panes)
	}
	if n, err := plan.Apply(t.Context()); err != nil || n != archiveBatch+1 {
		t.Fatalf("bulk move: %d %v", n, err)
	}
	if got := testutil.Git(t, repo, "for-each-ref", "--format=%(refname)", CheckpointRefPrefix); got != CheckpointRefPrefix+"unknown/1" {
		t.Fatal(got)
	}
}

// An older daemon sees no archive. It starts at 1 again if its pane
// resumes after the automatic move. Both saves must remain addressable.
func TestArchiveOlderDaemonResumes(t *testing.T) {
	repo := testutil.GitRepo(t)
	first := saveForArchive(t, repo, "idle")
	now := time.Now().Add(15 * 24 * time.Hour)
	if n, _, err := new(CheckpointIndex).Archive(t.Context(), repo, "", nil, archiveDefaults, now); err != nil || n != 1 {
		t.Fatalf("automatic move: %d %v", n, err)
	}
	msg := checkpointMessage(1, repo, CheckpointMeta{Pane: "idle", At: now})
	second := testutil.Git(t, repo, "commit-tree", "HEAD^{tree}", "-m", msg)
	testutil.Git(t, repo, "update-ref", first.Ref, second)
	check := func() []Checkpoint {
		t.Helper()
		list, err := ListCheckpoints(t.Context(), repo, "idle")
		if err != nil || len(list) != 2 || list[0].N != 1 || list[0].Commit != first.Commit || list[1].N != 2 || list[1].Commit != second {
			t.Fatalf("after the older daemon resumed: %+v %v", list, err)
		}
		return list
	}
	check()
	if n, _, err := new(CheckpointIndex).Archive(t.Context(), repo, "idle", nil, archiveDefaults, now); err != nil || n != 1 {
		t.Fatalf("second move: %d %v", n, err)
	}
	if err := DeleteCheckpoints(t.Context(), repo, check()[:1]); err != nil {
		t.Fatal(err)
	}
	list, err := ListCheckpoints(t.Context(), repo, "idle")
	if err != nil || len(list) != 1 || list[0].N != 2 || list[0].Commit != second {
		t.Fatalf("after deletion: %+v %v", list, err)
	}
}

func TestArchiveKeepsOriginalParentsWithReplacement(t *testing.T) {
	repo := testutil.GitRepo(t)
	move := func() string {
		t.Helper()
		if _, _, err := new(CheckpointIndex).Archive(t.Context(), repo, "pane", nil, archiveDefaults, time.Now()); err != nil {
			t.Fatal(err)
		}
		return testutil.Git(t, repo, "rev-parse", archiveRef("pane"))
	}
	saveForArchive(t, repo, "pane")
	first := move()
	cp := saveForArchive(t, repo, "pane")
	second := move()
	saveForArchive(t, repo, "pane")
	testutil.Git(t, repo, "replace", second, first)
	testutil.Git(t, repo, "pack-refs", "--all")
	move()
	testutil.Git(t, repo, "replace", "-d", second)
	testutil.Git(t, repo, "gc", "--prune=now")
	testutil.Git(t, repo, "cat-file", "-e", cp.Commit)
	list, err := ListCheckpoints(t.Context(), repo, "pane")
	if err != nil || len(list) != 3 || list[1].Commit != cp.Commit {
		t.Fatalf("lost %s after replacing an archive index: %+v %v", cp.Commit, list, err)
	}
}
