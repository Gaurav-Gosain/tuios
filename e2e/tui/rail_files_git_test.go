package tuie2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestRailFilesGitMarks checks the git marks of the rail's files section
// (#2425). A repository holds one modified, one untracked and one staged new
// file. The rail shows M, U and A at the right of those rows, and nothing on
// the clean file. After git add of the modified file it still shows M. After
// a commit of everything the marks go. The git commands run in the pane, so
// the marks follow the repository without a poll.
//
// Negative control, confirmed red: on main the rail draws no letters, and the
// wait for the M on mod.txt times out.
func TestRailFilesGitMarks(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), railGitIdentity...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q", "-b", "main")
	write("clean.txt", "clean\n")
	write("mod.txt", "one\n")
	git("add", ".")
	git("-c", "commit.gpgsign=false", "commit", "-q", "-m", "base")
	write("mod.txt", "two\n")
	write("new.txt", "new\n")
	write("add.txt", "add\n")
	git("add", "add.txt")

	term, _ := start(t, startOpts{cols: 140, rows: 40})
	waitBoot(t, term)
	newWindow(t, term)
	waitWindowCount(t, term, 1, "opening a shell for the listing")
	enterTerminalMode(t, term)
	runInShell(t, term, "cd "+dir+" && printf 'in-the-%s\\n' repo", "in-the-repo", uiTimeout)
	runInShell(t, term, `printf '\033]7;file://%s\033\\%s\n' "$PWD" mar""ked`, "marked", uiTimeout)
	runInShell(t, term, "clear; printf 'rea%s\\n' dy", "ready", uiTimeout)
	leaveTerminalMode(t, term)

	toggleSidebarViaPalette(t, term)
	want := func(step string, marks map[string]string) {
		t.Helper()
		if err := term.WaitFor(func(s tuitest.Screen) bool {
			for name, mark := range marks {
				if got, ok := railGitMarkOf(s, name); !ok || got != mark {
					return false
				}
			}
			return true
		}, uiTimeout); err != nil {
			got := map[string]string{}
			for name := range marks {
				got[name], _ = railGitMarkOf(term.Screen(), name)
			}
			copiesFrame(t, term, "rail-files-git-"+step+"-failed")
			t.Fatalf("ASSERTION %s: want marks %v, the rail shows %v: %v\n%s", step, marks, got, err, term.Snapshot())
		}
	}

	want("changed", map[string]string{"mod.txt": "M", "new.txt": "U", "add.txt": "A", "clean.txt": ""})
	copiesFrame(t, term, "rail-files-git-changed")

	enterTerminalMode(t, term)
	runInShell(t, term, "git add mod.txt; clear; printf 'sta%s\\n' ged", "staged", uiTimeout)
	leaveTerminalMode(t, term)
	want("staged", map[string]string{"mod.txt": "M", "new.txt": "U", "add.txt": "A"})

	enterTerminalMode(t, term)
	runInShell(t, term, "git add -A && "+strings.Join(railGitIdentity, " ")+" git -c commit.gpgsign=false commit -qm done; clear; printf 'commi%s\\n' tted", "committed", uiTimeout)
	leaveTerminalMode(t, term)
	want("committed", map[string]string{"mod.txt": "", "new.txt": "", "add.txt": "", "clean.txt": ""})
	copiesFrame(t, term, "rail-files-git-committed")

	alive(t, term, "after the git marks")
}

// railGitIdentity is the identity of the test repository's commits.
var railGitIdentity = []string{
	"GIT_AUTHOR_NAME=e2e", "GIT_AUTHOR_EMAIL=e2e",
	"GIT_COMMITTER_NAME=e2e", "GIT_COMMITTER_EMAIL=e2e",
}

// railGitMarkOf is the git mark at the right of the rail row that lists
// name: the letter, or "" for none. ok is false when no row lists name.
func railGitMarkOf(s tuitest.Screen, name string) (string, bool) {
	for line := range strings.SplitSeq(s.Text(), "\n") {
		i := strings.Index(line, " "+name+" ")
		if i < 0 {
			continue
		}
		rest := []rune(strings.TrimLeft(line[i+1+len(name):], " "))
		if len(rest) == 0 {
			return "", true
		}
		if strings.ContainsRune("MAUDRC", rest[0]) && (len(rest) == 1 || rest[1] == ' ' || !isRailLetter(rest[1])) {
			return string(rest[0]), true
		}
		return "", true
	}
	return "", false
}

// isRailLetter reports whether r can continue a word on the grid.
func isRailLetter(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
}
