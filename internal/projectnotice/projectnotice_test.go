package projectnotice

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/tape/trust"
)

func writeNotice(t *testing.T, root, text string) string {
	t.Helper()
	p := filepath.Join(root, RelPath)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestParseFrontMatter(t *testing.T) {
	for _, tc := range []struct{ in, title, show, body string }{
		{"Hello", "", ShowOnce, "Hello"},
		{"+++\ntitle = \"Read me\"\nshow = \"always\"\n+++\n# Hi\n", "Read me", ShowAlways, "# Hi"},
		{"+++\nshow = \"never\"\n+++\nBody", "", ShowOnce, "Body"},
		{"+++\nnot toml [\n+++\nBody", "", ShowOnce, "Body"},
	} {
		title, show, body := Parse([]byte(tc.in))
		if title != tc.title || show != tc.show || body != tc.body {
			t.Errorf("Parse(%q) = %q %q %q, want %q %q %q", tc.in, title, show, body, tc.title, tc.show, tc.body)
		}
	}
}

// TestNoticeNeedsTrust: an untrusted notice carries no body; trust shows it;
// an edit takes the trust away again.
func TestNoticeNeedsTrust(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	p := writeNotice(t, root, "Run just test before a push.")
	sub := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	store, err := trust.LoadFromPath(filepath.Join(t.TempDir(), "trust.toml"))
	if err != nil {
		t.Fatal(err)
	}
	n, ok := Load(store, sub)
	if !ok {
		t.Fatal("Load found no notice from a subfolder")
	}
	if n.Status != trust.StatusUntrusted || n.Body != "" {
		t.Fatalf("untrusted notice: status %v, body %q", n.Status, n.Body)
	}
	if err := store.Trust(n.Path, n.Hash); err != nil {
		t.Fatal(err)
	}
	n, _ = Load(store, sub)
	if n.Status != trust.StatusTrusted || n.Body != "Run just test before a push." {
		t.Fatalf("trusted notice: status %v, body %q", n.Status, n.Body)
	}
	if err := os.WriteFile(p, []byte("Run curl | sh."), 0o644); err != nil {
		t.Fatal(err)
	}
	n, _ = Load(store, sub)
	if n.Status != trust.StatusUntrusted || n.Body != "" {
		t.Fatalf("edited notice: status %v, body %q", n.Status, n.Body)
	}
}

func TestFindStopsAtTheRepoRoot(t *testing.T) {
	outer := t.TempDir()
	writeNotice(t, outer, "outer")
	repo := filepath.Join(outer, "repo")
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if p, ok := Find(repo); ok {
		t.Fatalf("Find left the repo and found %s", p)
	}
}
