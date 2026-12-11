package app

import (
	"os/exec"
	"strings"
	"testing"
)

// TestAPathForAnUnknownProgramReadsBackInFishAndPOSIX: a pane on another
// machine at a shell prompt reports no foreground program, and the program
// is unknown. fish reads \' and \\ inside single quotes as escapes, so the
// POSIX form of a name that holds them ends the quote early in fish. A
// pasted path for an unknown program must read back as the name in both.
func TestAPathForAnUnknownProgramReadsBackInFishAndPOSIX(t *testing.T) {
	name := "/tmp/qq\\'; echo ran; echo \\'"
	text, refusal := quoteDropPath(pasteDialectOf(""), name)
	if refusal != "" {
		t.Fatalf("setup: the name was refused: %s", refusal)
	}
	for _, shell := range []string{"fish", "sh"} {
		bin, err := exec.LookPath(shell)
		if err != nil {
			t.Logf("%s is not installed", shell)
			continue
		}
		args := []string{"-c", "printf '%s' " + text}
		if shell == "fish" {
			args = append([]string{"--no-config"}, args...)
		}
		out, err := exec.Command(bin, args...).CombinedOutput()
		if err != nil || string(out) != name {
			t.Errorf("ASSERTION: %s read the pasted %q back as %q (%v), want %q", shell, text, strings.TrimSpace(string(out)), err, name)
		}
	}
}
