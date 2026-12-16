package term

import (
	"os/exec"
	"testing"
)

func TestQuotePathReadsBackInEachShell(t *testing.T) {
	names := []string{"plain.txt", "two words.txt", `notes\';touch PROBE;#.txt`, `it's \ here.txt`, `trail\`}
	for _, shell := range []string{"fish", "bash", "zsh", "dash"} {
		bin, err := exec.LookPath(shell)
		if err != nil {
			continue
		}
		for _, name := range names {
			text, refusal := quotePath("linux", bin, name)
			if refusal != "" {
				t.Errorf("%s: refused %q: %s", shell, name, refusal)
				continue
			}
			args := []string{"-c", "printf '%s' " + text}
			if shell == "fish" {
				args = append([]string{"-N"}, args...)
			}
			cmd := exec.Command(bin, args...)
			cmd.Dir = t.TempDir()
			out, err := cmd.CombinedOutput()
			if err != nil || string(out) != name {
				t.Errorf("%s reads %q as %q (%v), want %q", shell, text, out, err, name)
			}
		}
	}
}
