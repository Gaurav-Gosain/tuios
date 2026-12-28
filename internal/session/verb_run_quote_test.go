package session

import (
	"os/exec"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/pastequote"
)

func TestRunArgsReachTheCommandWholeInEachShell(t *testing.T) {
	args := []string{"printf", "[%s]", `notes\';touch PROBE;#.txt`, "it's", "", "a b", `C:/";touch PROBE;#`, "c:/$(touch PROBE)"}
	want := `[notes\';touch PROBE;#.txt][it's][][a b][C:/";touch PROBE;#][c:/$(touch PROBE)]`
	for _, shell := range []string{"fish", "bash", "zsh", "dash"} {
		bin, err := exec.LookPath(shell)
		if err != nil {
			continue
		}
		line, verr := quoteRunArgs(pastequote.DialectFor("linux", shell), args)
		if verr != nil {
			t.Errorf("%s: refused: %v", shell, verr)
			continue
		}
		flags := []string{"-c", line}
		if shell == "fish" {
			flags = append([]string{"-N"}, flags...)
		}
		cmd := exec.Command(bin, flags...)
		dir := t.TempDir()
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil || string(out) != want {
			t.Errorf("%s ran %q and printed %q (%v), want %q", shell, line, out, err, want)
		}
	}
}

func TestRunArgsRefuseAWordNoShellCanTake(t *testing.T) {
	if line, verr := quoteRunArgs(pastequote.Unknown, []string{"echo", `a\';$b`}); verr == nil {
		t.Fatalf("an unknown shell got %q, want a refusal", line)
	}
}
