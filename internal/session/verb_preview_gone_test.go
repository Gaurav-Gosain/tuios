package session

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

// TestFilePreviewOfARemovedFile asks over a link for the details of a file that
// git still has.
//
// The ways this can fail, written down first:
//   - the lines of the file do not come, or not when its folder is gone too;
//   - the path is a pattern or a folder, and more files than one come back;
//   - a key that is removed is shown.
func TestFilePreviewOfARemovedFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, who := range []string{"AUTHOR", "COMMITTER"} {
		t.Setenv("GIT_"+who+"_NAME", "t")
		t.Setenv("GIT_"+who+"_EMAIL", "t@example.invalid")
	}
	resetDenyKeysCache(t)
	_, sp := startTestDaemon(t)
	repo := home
	put := func(rel, body string) {
		t.Helper()
		p := filepath.Join(repo, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put("keep.txt", "here\n")
	put("one.txt", "first line\n")
	put("old/deep/two.txt", "second line\n")
	put(".ssh/id_rsa", "dummy key\n")
	put(".ssh/config", "x\n")
	if err := os.Symlink(filepath.Join(home, ".ssh"), filepath.Join(home, "way")); err != nil {
		t.Skip(err)
	}
	testutil.Git(t, repo, "init", "-q")
	testutil.Git(t, repo, "add", "one.txt", "keep.txt", "old", ".ssh")
	testutil.Git(t, repo, "commit", "-q", "-m", "one")
	for _, name := range []string{"one.txt", "old", ".ssh/id_rsa"} {
		if err := os.RemoveAll(filepath.Join(repo, name)); err != nil {
			t.Fatal(err)
		}
	}
	link := dialLink(t, sp)
	ask := func(rel string, details bool) string {
		raw, _ := json.Marshal(map[string]any{"path": repo + "/" + rel, "details": details})
		return fmt.Sprintf(`{"id":1,"verb":"file-preview","params":%s}`, raw)
	}
	for rel, line := range map[string]string{"one.txt": "-first line", "old/deep/two.txt": "-second line"} {
		res := result(t, link.call(t, ask(rel, true)))
		if diff, _ := res["diff"].(string); res["git"] != "removed" || !strings.Contains(diff, line) || strings.Contains(diff, "dummy") {
			t.Errorf("ASSERTION: %s: %v", rel, res)
		}
	}
	mustRefuse(t, link.call(t, ask("one.txt", false)), ErrVerbNoFile, "a removed file has a preview")
	for _, rel := range []string{"old", ":(top,glob)**", ":/", "old/*", "never.txt"} {
		mustRefuse(t, link.call(t, ask(rel, true)), ErrVerbNoFile, "details of "+rel)
	}
	for _, rel := range []string{".ssh/id_rsa", "way/id_rsa"} {
		mustRefuse(t, link.call(t, ask(rel, true)), ErrVerbForbidden, "a link read a removed key at "+rel)
	}
}
