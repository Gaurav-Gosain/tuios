package watchtask

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestMatch(t *testing.T) {
	cases := []struct {
		pattern, rel string
		want         bool
	}{
		{"*.go", "main.go", true},
		{"*.go", "internal/app/a.go", true},
		{"*.go", "internal/app/a.ts", false},
		{"**/*.go", "a.go", true},
		{"**/*.go", "x/y/a.go", true},
		{"internal/**", "internal/a/b.go", true},
		{"internal/**/*.go", "internal/a/b.go", true},
		{"internal/**/*.go", "cmd/a/b.go", false},
		{"cmd/*/main.go", "cmd/tuios/main.go", true},
		{"cmd/*/main.go", "cmd/tuios/x/main.go", false},
		{"./src/*.ts", "src/app.ts", true},
	}
	for _, c := range cases {
		if got := Match(c.pattern, c.rel); got != c.want {
			t.Errorf("Match(%q, %q) = %v, want %v", c.pattern, c.rel, got, c.want)
		}
	}
	if !MatchAny(nil, "anything") {
		t.Error("no patterns must match every path")
	}
}

func gitRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	if out, err := exec.Command("git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	must(t, os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("build/\n*.log\n"), 0o644))
	must(t, os.MkdirAll(filepath.Join(dir, "build"), 0o755))
	must(t, os.MkdirAll(filepath.Join(dir, "src"), 0o755))
	must(t, os.WriteFile(filepath.Join(dir, "build", "out.go"), []byte("x"), 0o644))
	return dir
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func waitChange(w *watcher, d time.Duration) bool {
	select {
	case <-w.changed:
		return true
	case <-time.After(d):
		return false
	}
}

func TestWatcherCoalescesAndIgnores(t *testing.T) {
	dir := gitRepo(t)
	w, err := watchTree(dir, []string{"**/*.go"})
	if err != nil {
		t.Fatal(err)
	}
	defer w.close()

	for i := range 50 {
		must(t, os.WriteFile(filepath.Join(dir, "src", "a.go"), []byte{byte(i)}, 0o644))
	}
	if !waitChange(w, 5*time.Second) {
		t.Fatal("a write to src/a.go did not report a change")
	}
	if waitChange(w, 3*Settle) {
		t.Fatal("one burst of writes reported more than one change")
	}

	must(t, os.WriteFile(filepath.Join(dir, "build", "out.go"), []byte("y"), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "src", "notes.txt"), []byte("y"), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "src", "run.log"), []byte("y"), 0o644))
	if waitChange(w, 4*Settle) {
		t.Fatal("a change to an ignored or unmatched file reported a change")
	}

	must(t, os.MkdirAll(filepath.Join(dir, "src", "deep"), 0o755))
	time.Sleep(Settle)
	must(t, os.WriteFile(filepath.Join(dir, "src", "deep", "b.go"), []byte("z"), 0o644))
	if !waitChange(w, 5*time.Second) {
		t.Fatal("a file in a new folder did not report a change")
	}
}
