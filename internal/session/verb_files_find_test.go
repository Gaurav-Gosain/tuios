package session

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestFileFind asks for files by name, by age and by change, over a link.
//
// The ways this can fail, written down first:
//   - a name in ~/.ssh comes back;
//   - the best match is not first, or node_modules fills the list;
//   - changed names a file outside the folder, or misses a new or a deleted
//     one.
func TestFileFind(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	resetDenyKeysCache(t)
	_, sp := startTestDaemon(t)
	web := filepath.Join(home, "src", "web")
	put := func(rel, body string, age time.Duration) {
		t.Helper()
		p := filepath.Join(home, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-age)
		_ = os.Chtimes(p, at, at)
	}
	put(".ssh/token.pem", "dummy", 0)
	put("src/web/auth/token.go", "package auth\n", 3*time.Hour)
	put("src/web/auth/token_test.go", "package auth\n", 2*time.Hour)
	put("src/web/token/readme.md", "words\n", time.Hour)
	put("src/web/node_modules/x/token.js", "x", 0)
	put("src/web/.env.token", "x", 0)
	put("src/web/gone.txt", "x", 5*time.Hour)
	put("src/api/other.go", "package api\n", 0)
	link := dialLink(t, sp)
	find := func(params map[string]any) (names []string, git []string) {
		t.Helper()
		raw, _ := json.Marshal(params)
		res := result(t, link.call(t, fmt.Sprintf(`{"id":1,"verb":"file-find","params":%s}`, raw)))
		entries, _ := res["entries"].([]any)
		for _, e := range entries {
			m := e.(map[string]any)
			names = append(names, m["rel"].(string))
			word, _ := m["git"].(string)
			git = append(git, word)
		}
		return names, git
	}
	want := func(what string, got []string, want ...string) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Errorf("ASSERTION: %s: got %q, want %q", what, got, want)
		}
	}
	names, _ := find(map[string]any{"dir": web, "query": "token.go"})
	want("by name", names, "auth/token.go")
	names, _ = find(map[string]any{"dir": web, "query": "TOKEN auth"})
	want("two words", names, "auth/token.go", "auth/token_test.go")
	names, _ = find(map[string]any{"dir": web, "what": "recent", "limit": 3})
	want("recent", names, "token/readme.md", "auth/token_test.go", "auth/token.go")
	names, _ = find(map[string]any{"dir": home, "query": "token", "hidden": true})
	if slices.ContainsFunc(names, func(n string) bool { return strings.HasPrefix(n, ".ssh") }) || !slices.Contains(names, "src/web/.env.token") {
		t.Errorf("ASSERTION: hidden names over a link: %q", names)
	}
	raw, _ := json.Marshal(map[string]any{"dir": filepath.Join(home, ".ssh")})
	mustRefuse(t, link.call(t, `{"id":2,"verb":"file-find","params":`+string(raw)+`}`), ErrVerbForbidden, "a link searched ~/.ssh")
	names, _ = find(map[string]any{"dir": web, "what": "changed"})
	want("changed without git", names)

	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = filepath.Join(home, "src")
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_SYSTEM="+os.DevNull,
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	put("src/.gitignore", "node_modules\n", 0)
	git("init", "-q")
	git("add", "-A")
	git("commit", "-q", "-m", "one")
	put("src/web/auth/token.go", "package auth // two\n", 0)
	put("src/web/a new file.txt", "x", 0)
	put("src/api/other.go", "package api // two\n", 0)
	if err := os.Remove(filepath.Join(web, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	names, words := find(map[string]any{"dir": web, "what": "changed"})
	want("changed", names, "a new file.txt", "auth/token.go", "gone.txt")
	want("what git says", words, "untracked", "modified", "deleted")
}
