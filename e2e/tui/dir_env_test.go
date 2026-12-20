package tuie2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func dirEnvCLI(base string, args ...string) (string, error) {
	cmd := exec.Command(tuiosBin, args...)
	cmd.Env = siEnv(base)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func dirEnvGreeting(t *testing.T, base, sess, dir string) string {
	t.Helper()
	id, err := tuiosOut(base, "new-window", "-s", sess, "--cwd", dir, "--print-id")
	if err != nil {
		t.Fatalf("new-window: %v\n%s", err, id)
	}
	out := siRunOK(t, base, sess, strings.TrimSpace(id), `printf 'G=%s P=%s\n' "${GREETING-unset}" "${LD_PRELOAD-unset}"`)
	at := strings.LastIndex(out, "G=")
	if at < 0 {
		t.Fatalf("the pane printed no G= line:\n%s", out)
	}
	return strings.TrimSpace(out[at:])
}

// TestDirEnvNeedsApproval opens shell panes in a folder with a .tuios-env
// file, on a daemon that keeps a bash warm.
//
// How it could pass wrongly, and what holds each case:
//   - The variables could reach a shell before approval: the first pane
//     must print unset.
//   - A pane could approve the file for itself: tuios env approve from a
//     pane must fail, and the next pane must still print unset.
//   - A warm shell could skip the variables, or keep old ones: two panes
//     open after the approval, so the second takes a warm shell, and both
//     must print hello. After an edit, a new pane must print unset again.
//   - A refused name could slip through: LD_PRELOAD must stay unset.
//   - A symbolic link could carry the approval of its target: approving
//     the link must fail and its pane must print unset.
func TestDirEnvNeedsApproval(t *testing.T) {
	requireReal(t, "reads the variables of real shells")
	bash := needTool(t, "bash")
	const sess = "direnv"
	base := siSession(t, sess, bash, "\n[shell]\nwarm_shells = 1\n", map[string]string{
		".bashrc":         "PS1='env$ '\n",
		"proj/.tuios-env": "# project variables\nGREETING=hello\nLD_PRELOAD=/tmp/evil.so\n",
	}, nil)
	home := xdgDir(base, "HOME")
	proj := filepath.Join(home, "proj")
	file := filepath.Join(proj, ".tuios-env")
	const before = "G=unset P=unset"

	if got := dirEnvGreeting(t, base, sess, proj); got != before {
		t.Fatalf("ASSERTION: a pane got the variables before approval: %s", got)
	}

	id, err := tuiosOut(base, "new-window", "-s", sess, "--cwd", proj, "--print-id")
	if err != nil {
		t.Fatalf("new-window: %v\n%s", err, id)
	}
	out, code := siRun(t, base, sess, strings.TrimSpace(id), "tuios env approve")
	if code == 0 || !strings.Contains(out, "panel") {
		t.Fatalf("ASSERTION: tuios env approve from a pane did not refuse (exit %d):\n%s", code, out)
	}
	if got := dirEnvGreeting(t, base, sess, proj); got != before {
		t.Fatalf("ASSERTION: a pane approved the file for itself: %s", got)
	}

	if out, err := dirEnvCLI(base, "env", "approve", file, "--yes"); err != nil {
		t.Fatalf("env approve: %v\n%s", err, out)
	}
	for i := range 2 {
		if got := dirEnvGreeting(t, base, sess, proj); got != "G=hello P=unset" {
			t.Fatalf("ASSERTION: pane %d after approval printed %s", i, got)
		}
	}

	if err := os.WriteFile(file, []byte("GREETING=changed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := dirEnvGreeting(t, base, sess, proj); got != before {
		t.Fatalf("ASSERTION: an edit did not cancel the approval: %s", got)
	}

	linked := filepath.Join(home, "linked")
	if err := os.MkdirAll(linked, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(file, filepath.Join(linked, ".tuios-env")); err != nil {
		t.Fatal(err)
	}
	if out, err := dirEnvCLI(base, "env", "approve", filepath.Join(linked, ".tuios-env"), "--yes"); err == nil || !strings.Contains(out, "symbolic link") {
		t.Fatalf("ASSERTION: a symbolic link was approved (%v):\n%s", err, out)
	}
	if out, err := dirEnvCLI(base, "env", "approve", file, "--yes"); err != nil {
		t.Fatalf("env approve: %v\n%s", err, out)
	}
	if got := dirEnvGreeting(t, base, sess, linked); got != before {
		t.Fatalf("ASSERTION: a symbolic link carried the approval of its target: %s", got)
	}
}
