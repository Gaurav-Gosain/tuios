package worktree

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

// TestCheckpointKeepsAFolderReplacedByALink: a checkpoint is saved when a
// folder became a link or a file, or a file or a link became a folder, and
// its tree holds what git add --all stages. A restore goes back to the files
// before and forward again.
func TestCheckpointKeepsAFolderReplacedByALink(t *testing.T) {
	outside := t.TempDir()
	put := func(root, name, body string) {
		t.Helper()
		full := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	link := func(root, name, target string) {
		t.Helper()
		if err := os.RemoveAll(filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
	folder := func(root, name string) {
		t.Helper()
		if err := os.Remove(filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
		put(root, name+"/in", "in\n")
	}
	put(outside, "config", "x\n")
	cases := map[string]func(repo string){
		"a link outside":           func(r string) { link(r, "dir", outside) },
		"a link inside":            func(r string) { link(r, "dir", "real") },
		"a link to the same files": func(r string) { put(r, "copy/config", "x\n"); put(r, "copy/sub/deep", "x\n"); link(r, "dir", "copy") },
		"a dangling link":          func(r string) { link(r, "dir", "nowhere") },
		"a deeper link":            func(r string) { link(r, "dir/sub", "../real") },
		"an ignored link":          func(r string) { link(r, "dir", outside); put(r, ".git/info/exclude", "/dir\n") },
		"a folder to a file":       func(r string) { link(r, "dir", "x"); _ = os.Remove(filepath.Join(r, "dir")); put(r, "dir", "f\n") },
		"a file to a folder":       func(r string) { folder(r, "file") },
		"a link to a folder":       func(r string) { folder(r, "ln") },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			repo := testutil.GitRepo(t)
			for _, p := range []string{"dir/config", "dir/sub/deep", "real/config", "file"} {
				put(repo, p, "x\n")
			}
			link(repo, "ln", "file")
			testutil.Git(t, repo, "add", ".")
			testutil.Git(t, repo, "commit", "-q", "-m", "base")
			meta := CheckpointMeta{Pane: "0123456789abcdef"}
			before, _, err := SaveCheckpoint(t.Context(), repo, meta, 0)
			if err != nil {
				t.Fatal(err)
			}
			change(repo)
			for _, limit := range []int64{0, 1 << 20} {
				meta.MaxUntracked, meta.Kind = limit, CheckpointSafety
				after, saved, err := SaveCheckpoint(t.Context(), repo, meta, 0)
				if err != nil || !saved {
					t.Fatalf("limit %d: the checkpoint was not saved: %v", limit, err)
				}
				index := []string{"GIT_INDEX_FILE=" + filepath.Join(t.TempDir(), "index")}
				var want string
				for _, args := range [][]string{{"read-tree", "HEAD"}, {"add", "--all"}, {"write-tree"}} {
					if want, err = runCtx(t.Context(), repo, index, args...); err != nil {
						t.Fatal(err)
					}
				}
				if want = strings.TrimSpace(want); after.Tree != want {
					t.Errorf("limit %d: the checkpoint holds\n%s\ngit add --all stages\n%s", limit,
						testutil.Git(t, repo, "ls-tree", "-r", after.Tree), testutil.Git(t, repo, "ls-tree", "-r", want))
				}
				if name == "an ignored link" {
					continue
				}
				for _, step := range [][2]string{{after.Tree, before.Tree}, {before.Tree, after.Tree}} {
					if _, err := RestoreTree(t.Context(), repo, step[0], step[1]); err != nil {
						t.Fatalf("limit %d: restore: %v", limit, err)
					}
					if now, _, err := SnapshotTree(t.Context(), repo, limit); err != nil || now != step[1] {
						t.Errorf("limit %d: after the restore the files are tree %s, %v, want %s", limit, now, err, step[1])
					}
				}
			}
			if body, err := os.ReadFile(filepath.Join(outside, "config")); err != nil || string(body) != "x\n" {
				t.Errorf("the file outside the repository is now %q, %v", body, err)
			}
		})
	}
}
