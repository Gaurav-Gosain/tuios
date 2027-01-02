package worktree

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/gitstate"
	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

func refOwnCommitsByGit(path string) (int, error) {
	out, err := run(path, "rev-list", "--count", "HEAD", "--not", "--branches", "--tags", "--remotes")
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(out))
}

func refAheadByGit(path, base string) (int, error) {
	out, err := run(path, "rev-list", "--count", base+"..HEAD")
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(out))
}

func refMergedTipsByGit(path, base string) (refs, tips []string, err error) {
	refs = []string{base}
	tips, err = revParse(path, "HEAD", base+"^{commit}", base+"@{upstream}^{commit}")
	if err == nil {
		up, uerr := run(path, "rev-parse", "--abbrev-ref", base+"@{upstream}")
		if uerr == nil && strings.TrimSpace(up) != "" {
			refs = append(refs, strings.TrimSpace(up))
		} else {
			tips = tips[:2]
		}
		return refs, tips, nil
	}
	tips, err = revParse(path, "HEAD", base+"^{commit}")
	return refs, tips, err
}

func TestWorktreeRefFastPathsMatchGit(t *testing.T) {
	repo := testutil.GitRepo(t)
	mainSHA := testutil.Git(t, repo, "rev-parse", "HEAD")

	wt := filepath.Join(t.TempDir(), "wt-clean")
	testutil.Git(t, repo, "worktree", "add", "-q", "-b", "feat/clean", "--", wt)

	assertParity := func(label, dir, base string) {
		t.Helper()
		gotOwn, gotOwnErr := OwnCommits(dir)
		wantOwn, wantOwnErr := refOwnCommitsByGit(dir)
		if (gotOwnErr != nil) != (wantOwnErr != nil) || gotOwn != wantOwn {
			t.Fatalf("%s OwnCommits: got (%d, %v), want (%d, %v)", label, gotOwn, gotOwnErr, wantOwn, wantOwnErr)
		}
		gotAhead, gotAheadErr := Ahead(dir, base)
		wantAhead, wantAheadErr := refAheadByGit(dir, base)
		if (gotAheadErr != nil) != (wantAheadErr != nil) || gotAhead != wantAhead {
			t.Fatalf("%s Ahead(%s): got (%d, %v), want (%d, %v)", label, base, gotAhead, gotAheadErr, wantAhead, wantAheadErr)
		}
		if tips, ok := gitstate.Tips(dir, base); ok && tips[1] != "" && tips[2] != "" {
			wantTips, err := revParse(dir, "HEAD", base+"^{commit}")
			if err != nil {
				t.Fatalf("%s revParse: %v", label, err)
			}
			gotTips := []string{tips[1], tips[2]}
			if strings.Join(gotTips, "|") != strings.Join(wantTips, "|") {
				t.Fatalf("%s Tips(%s): got %v, want %v", label, base, gotTips, wantTips)
			}
		}
	}

	assertParity("clean-wt", wt, "main")
	assertParity("clean-wt-sha", wt, mainSHA)

	if into, err := Merged(wt, repo, "", mainSHA, "main"); err != nil || into != "" {
		t.Fatalf("clean-wt Merged(start=mainSHA): got (%q, %v), want (\"\", nil)", into, err)
	}

	if err := os.WriteFile(filepath.Join(wt, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.Git(t, wt, "add", "a.txt")
	testutil.Git(t, wt, "commit", "-q", "-m", "one")
	assertParity("ahead-1", wt, "main")
	assertParity("ahead-1-sha", wt, mainSHA)

	testutil.Git(t, repo, "pack-refs", "--all")
	assertParity("packed-refs", wt, "main")

	bare := filepath.Join(t.TempDir(), "remote.git")
	testutil.Git(t, repo, "clone", "--bare", "-q", repo, bare)
	testutil.Git(t, repo, "remote", "add", "origin", bare)
	testutil.Git(t, repo, "fetch", "-q", "origin")
	testutil.Git(t, repo, "branch", "--set-upstream-to=origin/main", "main")
	assertParity("with-upstream", wt, "main")

	testutil.Git(t, wt, "checkout", "-q", "--detach", "HEAD")
	assertParity("detached-on-branch", wt, "main")
	if err := os.WriteFile(filepath.Join(wt, "b.txt"), []byte("two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.Git(t, wt, "add", "b.txt")
	testutil.Git(t, wt, "commit", "-q", "-m", "detached-own")
	assertParity("detached-own-commit", wt, "main")
	if n, err := OwnCommits(wt); err != nil || n != 1 {
		t.Fatalf("detached own commit: got (%d, %v), want (1, nil)", n, err)
	}

	testutil.Git(t, repo, "tag", "main", mainSHA)
	if _, ok := gitstate.Tips(wt, "main"); ok {
		t.Fatalf("Tips should fall back when refs/tags/main collides with branch main")
	}
	assertParity("tag-collision", wt, "main")
	testutil.Git(t, repo, "tag", "-d", "main")

	empty := filepath.Join(t.TempDir(), "unborn")
	if err := os.MkdirAll(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.Git(t, empty, "init", "-q", "-b", "main")
	if _, err := OwnCommits(empty); err == nil {
		t.Fatalf("unborn OwnCommits: expected error, got nil")
	}
	if _, ok := gitstate.Tips(empty, "main"); ok {
		t.Fatalf("unborn Tips: expected fallback")
	}
}

func TestAheadFullObjectIDBeatsSameNameBranch(t *testing.T) {
	repo := testutil.GitRepo(t)
	parentSHA := testutil.Git(t, repo, "rev-parse", "HEAD")
	if err := os.WriteFile(filepath.Join(repo, "c2.txt"), []byte("two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.Git(t, repo, "add", "c2.txt")
	testutil.Git(t, repo, "commit", "-q", "-m", "c2")
	testutil.Git(t, repo, "branch", parentSHA, "HEAD")

	got, err := Ahead(repo, parentSHA)
	if err != nil {
		t.Fatalf("Ahead(%s): %v", parentSHA, err)
	}
	want, err := refAheadByGit(repo, parentSHA)
	if err != nil {
		t.Fatalf("refAheadByGit(%s): %v", parentSHA, err)
	}
	if got != want || got != 1 {
		t.Fatalf("Ahead(%s) = %d, want %d (git)", parentSHA, got, want)
	}
}

func TestMergedUpstreamWithSectionComment(t *testing.T) {
	repo := testutil.GitRepo(t)
	startSHA := testutil.Git(t, repo, "rev-parse", "HEAD")
	wt := filepath.Join(t.TempDir(), "wt-comment")
	testutil.Git(t, repo, "worktree", "add", "-q", "-b", "wt/comment", wt, "main")
	if err := os.WriteFile(filepath.Join(wt, "f.txt"), []byte("feat\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.Git(t, wt, "add", "f.txt")
	testutil.Git(t, wt, "commit", "-q", "-m", "feat")
	wtSHA := testutil.Git(t, wt, "rev-parse", "HEAD")
	testutil.Git(t, repo, "branch", "feature", wtSHA)

	cfgPath := filepath.Join(repo, ".git", "config")
	orig, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	extra := "\n[branch \"main\"] # local\n\tremote = .\n\tmerge = refs/heads/feature\n"
	if err := os.WriteFile(cfgPath, append(orig, extra...), 0o644); err != nil {
		t.Fatal(err)
	}

	into, err := Merged(wt, repo, "", startSHA, "main")
	if err != nil {
		t.Fatalf("Merged: %v", err)
	}
	if into != "feature" {
		t.Fatalf("Merged = %q, want feature", into)
	}
}

func TestMergedUpstreamThroughSymbolicRef(t *testing.T) {
	repo := testutil.GitRepo(t)
	startSHA := testutil.Git(t, repo, "rev-parse", "HEAD")
	wt := filepath.Join(t.TempDir(), "wt-sym")
	testutil.Git(t, repo, "worktree", "add", "-q", "-b", "wt/sym", wt, "main")
	if err := os.WriteFile(filepath.Join(wt, "f.txt"), []byte("feat\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.Git(t, wt, "add", "f.txt")
	testutil.Git(t, wt, "commit", "-q", "-m", "feat")
	wtSHA := testutil.Git(t, wt, "rev-parse", "HEAD")
	testutil.Git(t, repo, "branch", "feature", wtSHA)
	testutil.Git(t, repo, "symbolic-ref", "refs/heads/alias", "refs/heads/feature")
	testutil.Git(t, repo, "config", "branch.main.remote", ".")
	testutil.Git(t, repo, "config", "branch.main.merge", "refs/heads/alias")

	into, err := Merged(wt, repo, "", startSHA, "main")
	if err != nil {
		t.Fatalf("Merged: %v", err)
	}
	if into != "feature" {
		t.Fatalf("Merged = %q, want feature", into)
	}
}
