package session

import (
	"os"
	"path/filepath"
	"testing"
)

// TestSameRootAgreesWithCanonRoot: the quick answer for another folder name is
// the one the full resolution of the path gives, for links, for folders that
// are gone and for paths below a link.
func TestSameRootAgreesWithCanonRoot(t *testing.T) {
	dir := canonRoot(t.TempDir())
	for _, d := range []string{"real/repo", "real/other", "b/repo"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for link, to := range map[string]string{"link": "real", "alias": "real/repo", "b/loop": "loop", "dead": "gone/repo"} {
		if err := os.Symlink(to, filepath.Join(dir, link)); err != nil {
			t.Skip("no symlinks here")
		}
	}
	paths := []string{"real/repo", "link/repo", "alias", "real/other", "link/other", "b/repo", "b/loop", "dead", "gone/repo", "link/gone", "real/gone", "link/repo/", "real/other/../repo", "real/repo/."}
	same := 0
	for _, root := range []string{"real/repo", "gone/repo", "real/gone", "real/other"} {
		root = canonRoot(filepath.Join(dir, root))
		for _, p := range append(paths, "") {
			full := p
			if p != "" {
				full = dir + "/" + p
			}
			want := canonRoot(full) == root
			if got := sameRoot(full, root); got != want {
				t.Errorf("sameRoot(%q, %q) = %v, want %v", full, root, got, want)
			}
			if want {
				same++
			}
		}
	}
	if same < 6 {
		t.Fatalf("only %d paths are the same root", same)
	}
}
