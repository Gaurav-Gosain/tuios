package session

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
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

// TestFileFindKeepsToTheLinkPolicy holds file-find to the rules of the other
// file verbs for a linked machine.
//
// The ways this can fail, written down first:
//   - a machine without the files right searches;
//   - a search starts outside files_read_roots, or in a link that leads out;
//   - a link to a key is named, or the search goes through a link to a folder;
//   - changed names a denied file, or runs a program that the config of the
//     repository names.
func TestFileFindKeepsToTheLinkPolicy(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	resetDenyKeysCache(t)
	d, sp := startTestDaemon(t)
	src := filepath.Join(home, "src")
	put := func(rel, body string) string {
		t.Helper()
		p := filepath.Join(home, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	symlink := func(to, rel string) {
		t.Helper()
		if err := os.Symlink(to, filepath.Join(home, filepath.FromSlash(rel))); err != nil {
			t.Fatal(err)
		}
	}
	key := put(".ssh/id_ed25519", "dummy")
	put("other/plan.txt", "x")
	put("src/plan.txt", "one\n")
	put("inbox/plan.txt", "x")
	symlink(key, "src/plan-key")
	symlink(filepath.Join(home, "other"), "src/plan-out")
	symlink(filepath.Join(home, ".ssh"), "src/plan-ssh")
	symlink("plan.txt", "src/plan-near")
	d.SetLinkPolicies(map[string]config.HostConfig{
		"viewer": {Allow: []string{config.LinkAllowList}},
		"reader": {Allow: []string{config.LinkAllowFiles}, FilesReadRoots: []string{src}, FilesRoots: []string{filepath.Join(home, "inbox")}},
	})
	as := func(name string) *verbConn {
		c := dialLink(t, sp)
		result(t, linkPeer(t, c, name))
		return c
	}
	viewer, reader := as("viewer"), as("reader")
	for _, what := range []string{"name", "recent", "changed"} {
		mustRefuse(t, callP(viewer, t, "file-find", map[string]any{"dir": src, "what": what}), ErrVerbForbidden, what+" without the files right")
		for _, dir := range []string{home, filepath.Join(home, "other"), filepath.Join(src, "plan-out"), filepath.Join(src, "plan-ssh"), filepath.Join(home, ".ssh"), filepath.Join(src, "..", "other")} {
			mustRefuse(t, callP(reader, t, "file-find", map[string]any{"dir": dir, "what": what}), ErrVerbForbidden, what+" in "+dir)
		}
	}
	find := func(dir, what string) []string {
		t.Helper()
		res := result(t, callP(reader, t, "file-find", map[string]any{"dir": dir, "what": what, "query": "plan", "hidden": true}))
		var names []string
		for _, e := range res["entries"].([]any) {
			names = append(names, e.(map[string]any)["rel"].(string))
		}
		slices.Sort(names)
		return names
	}
	if got := find(src, "name"); !slices.Equal(got, []string{"plan-near", "plan-out", "plan.txt"}) {
		t.Errorf("ASSERTION: by name: %q", got)
	}
	if got := find(filepath.Join(home, "inbox"), "name"); !slices.Equal(got, []string{"plan.txt"}) {
		t.Errorf("ASSERTION: in the folder it may write: %q", got)
	}

	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = src
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_SYSTEM="+os.DevNull)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git("init", "-q")
	git("add", "plan.txt")
	ran := filepath.Join(home, "ran")
	git("config", "filter.x.clean", "touch "+ran+"; cat")
	git("config", "core.fsmonitor", "touch "+ran)
	put("src/.gitattributes", "*.txt filter=x\n")
	put("src/plan.txt", "two\n")
	if got := find(src, "changed"); !slices.Equal(got, []string{"plan-near", "plan-out", "plan.txt"}) {
		t.Errorf("ASSERTION: changed: %q", got)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("ASSERTION: a search ran a program that the repository names")
	}
	git("status", "--porcelain")
	if _, err := os.Stat(ran); err != nil {
		t.Error("ASSERTION: the program of the repository never runs, so this test shows nothing")
	}
}

func TestFindFilesDoesNotFollowSymlinkRoot(t *testing.T) {
	base := t.TempDir()
	realDir := filepath.Join(base, "real")
	if err := os.MkdirAll(realDir, 0o700); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-time.Hour).Truncate(time.Second)
	for i := range 10 {
		p := filepath.Join(realDir, fmt.Sprintf("f%02d.txt", i))
		if err := os.WriteFile(p, []byte("x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	linkDir := filepath.Join(base, "link")
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, recent := range []bool{false, true} {
		gotReal, _ := findFiles(ctx, realDir, nil, recent, false, 4, nil)
		if len(gotReal) != 4 {
			t.Fatalf("recent=%t real dir: got %d entries, want 4", recent, len(gotReal))
		}
		gotLink, capped := findFiles(ctx, linkDir, nil, recent, false, 4, nil)
		if len(gotLink) != 0 || capped {
			t.Fatalf("recent=%t symlink root: got (%d entries, capped=%t), want (0, false)", recent, len(gotLink), capped)
		}
	}
}
