package worktree

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestOwnerRepoNeedsBothSides: a linked worktree belongs to its repository
// only while the repository names it back. A folder that carries a copied or a
// made-up .git file, a submodule-like .git file and a clone do not.
//
// Negative control: without the comparison with the gitdir file, the copied
// .git file belongs to the repository.
func TestOwnerRepoNeedsBothSides(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = base
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	put := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	repo, wt := filepath.Join(base, "repo"), filepath.Join(base, "wt")
	git("init", "-q", "repo")
	git("-C", "repo", "worktree", "add", "-q", "--orphan", "-b", "side", wt)
	put(filepath.Join(wt, "sub", "file"), "x")

	for _, dir := range []string{repo, wt, filepath.Join(wt, "sub")} {
		if h, ok := OwnerRepo(dir); !ok || h.Repo != repo || h.Dir != dir {
			t.Errorf("%s belongs to %+v, %v, want %s", dir, h, ok, repo)
		}
	}

	pointer, err := os.ReadFile(filepath.Join(wt, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	put(filepath.Join(base, "copied", ".git"), string(pointer))
	put(filepath.Join(base, "made", ".git"), "gitdir: "+filepath.Join(base, "made", "worktrees", "x"))
	put(filepath.Join(base, "made", "worktrees", "x", "commondir"), filepath.Join(repo, ".git"))
	put(filepath.Join(base, "made", "worktrees", "x", "gitdir"), filepath.Join(base, "made", ".git"))
	put(filepath.Join(base, "straight", ".git"), "gitdir: "+filepath.Join(repo, ".git"))
	if err := os.MkdirAll(filepath.Join(base, "linked"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(repo, ".git"), filepath.Join(base, "linked", ".git")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"copied", "made", "straight", "linked"} {
		if h, ok := OwnerRepo(filepath.Join(base, name)); ok {
			t.Errorf("%s belongs to %+v, want no repository", name, h)
		}
	}
	if h, ok := OwnerRepo("repo"); ok {
		t.Errorf("a relative path belongs to %+v", h)
	}
}
