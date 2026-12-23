package main

import (
	"os/exec"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

func TestQuotePathReadsBackInEachShell(t *testing.T) {
	names := []string{
		"plain.txt",
		"two words.txt",
		`notes\';touch PROBE;#.txt`,
		`it's \ here.txt`,
		`trail\`,
	}
	for _, shell := range []string{"fish", "bash", "zsh", "dash"} {
		bin, err := exec.LookPath(shell)
		if err != nil {
			continue
		}
		for _, name := range names {
			text, refusal := quotePath("linux", shell, name)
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

func TestQuotePathUnknownProgramRefusesMixedQuotes(t *testing.T) {
	text, refusal := quotePath("linux", "xonsh", `a\';$b".txt`)
	if refusal == "" {
		t.Fatalf("an unknown program got %q, want a refusal", text)
	}
}

// TestPasteDoesNotTrustThePaneTitle pastes in panes whose record names the
// wrong shell: a title that is the name of a folder or that a program printed,
// and a session shell that runs another shell. The text must read back as the
// file name in every shell.
func TestPasteDoesNotTrustThePaneTitle(t *testing.T) {
	name := `notes\';touch PROBE;#.txt`
	for _, p := range []proto.Pane{
		{ID: "p1", Shell: "fish", Process: "bash"},
		{ID: "p1", Shell: "bash", Process: "fish"},
		{ID: "p1", Shell: "fish"},
		{ID: "p1", Shell: "bash"},
	} {
		a := &App{hosts: []*host{{conn: connConnecting}}}
		a.st.Sessions = []proto.Session{{ID: "s1", Panes: []proto.Pane{p}}}
		text, refusal := quotePath("linux", a.pasteProgram("p1"), name)
		if refusal != "" {
			t.Fatalf("refused %q: %s", name, refusal)
		}
		for _, shell := range []string{"fish", "bash", "zsh", "dash"} {
			bin, err := exec.LookPath(shell)
			if err != nil {
				continue
			}
			args := []string{"-c", "printf '%s' " + text}
			if shell == "fish" {
				args = append([]string{"-N"}, args...)
			}
			cmd := exec.Command(bin, args...)
			cmd.Dir = t.TempDir()
			if out, err := cmd.CombinedOutput(); err != nil || string(out) != name {
				t.Errorf("ASSERTION: a pane recorded as %s with title %q pastes %s, and %s reads %q (%v)", p.Shell, p.Process, text, shell, out, err)
			}
		}
	}
}
