package lint

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestCommitCheckCatchesEachForm is the negative control of
// scripts/commit-check.sh, the commits check of the gate: a subject that is
// not a conventional commit and each tool attribution line fail, and a
// conventional subject, a merge and a human co-author pass.
func TestCommitCheckCatchesEachForm(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash")
	}
	script := filepath.Join(repoRoot(t), "scripts", "commit-check.sh")
	for _, c := range []struct {
		msg  string
		pass bool
	}{
		{"fix(app): tile again after a push\n\nThe body.\n", true},
		{"feat!: drop the old flag\n", true},
		{"Merge main into guios/land\n", true},
		{"fix: a thing\n\nCo-authored-by: A Person <a-person>\n", true},
		{"Fixed the thing\n", false},
		{"fix:missing space\n", false},
		{"fix: a thing\n\nClaude-Session: abc\n", false},
		{"fix: a thing\n\nCo-authored-by: Claude <bot>\n", false},
		{"fix: a thing\n\nGenerated with a tool\n", false},
	} {
		cmd := exec.Command(bash, script, "-")
		cmd.Stdin = strings.NewReader(c.msg)
		out, err := cmd.CombinedOutput()
		if passed := err == nil; passed != c.pass {
			t.Errorf("commit-check.sh on %q: passed %v, want %v\n%s", c.msg, passed, c.pass, out)
		}
	}
}
