package main

import (
	"os/exec"
	"strings"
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

func TestPasteProgramPrefersTheForegroundProgram(t *testing.T) {
	a := &App{hosts: []*host{{conn: connConnecting}}}
	a.st.Sessions = []proto.Session{{ID: "s1", Panes: []proto.Pane{{ID: "p1", Shell: "bash", Process: "fish"}, {ID: "p2", Shell: "zsh"}}}}
	if got := a.pasteProgram("p1"); got != "fish" {
		t.Errorf("p1 pastes for %q, want fish", got)
	}
	if got := a.pasteProgram("p2"); !strings.EqualFold(got, "zsh") {
		t.Errorf("p2 pastes for %q, want zsh", got)
	}
}
