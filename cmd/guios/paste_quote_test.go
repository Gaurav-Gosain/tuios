package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

func pasteApp(h *host, p proto.Pane) *App {
	a := &App{hosts: []*host{{conn: connConnecting}}}
	if h != nil {
		a.hosts = append(a.hosts, h)
		a.owner = map[string]*host{p.ID: h}
	}
	a.st.Sessions = []proto.Session{{ID: "s1", Panes: []proto.Pane{p}}}
	return a
}

// TestAPathPastedOnAnotherMachineRunsNothing: the name of a file sent to
// another machine reaches the shell of a pane there, and guios does not know
// which shell that is.
func TestAPathPastedOnAnotherMachineRunsNothing(t *testing.T) {
	a := pasteApp(&host{name: "box", info: proto.HostInfo{OS: "linux"}}, proto.Pane{ID: "p1", Shell: "bash", Process: "bash"})
	for _, name := range []string{"/tmp/pasted/a;touch PROBE", "/tmp/pasted/two words", "/tmp/pasted/a’;touch PROBE;#", "/tmp/pasted/$(touch PROBE)", "/tmp/pasted/a&touch PROBE&"} {
		text, ok := a.quoteFor("p1", name)
		if !ok {
			t.Errorf("refused %q: %s", name, a.lastToast)
			continue
		}
		for shell, args := range map[string][]string{"fish": {"-N", "-c", "printf %s "}, "bash": {"-c", "printf %s "}, "zsh": {"-f", "-c", "printf %s "}, "dash": {"-c", "printf %s "}, "nu": {"-n", "-c", "^printf %s "}} {
			bin, err := exec.LookPath(shell)
			if err != nil {
				continue
			}
			args[len(args)-1] += text
			cmd := exec.Command(bin, args...)
			cmd.Dir = t.TempDir()
			out, err := cmd.CombinedOutput()
			if err != nil || string(out) != name {
				t.Errorf("ASSERTION: %s reads the pasted %s as %q (%v), want %q", shell, text, out, err, name)
			}
			if _, err := os.Stat(filepath.Join(cmd.Dir, "PROBE")); err == nil {
				t.Errorf("ASSERTION: %s ran a part of the name %q", shell, name)
			}
		}
	}
	if text, ok := a.quoteFor("p1", "/tmp/ok", `/tmp/a'b";touch PROBE;#`); ok || !strings.Contains(a.lastToast, "tuios did not paste it") {
		t.Errorf("a name that no quotes hold gives %q with the notice %q, want a refusal", text, a.lastToast)
	}
}

// TestAPathPastedOnAWindowsMachineFollowsItsShell: cmd reads no single quotes,
// so a & in them starts a second command.
func TestAPathPastedOnAWindowsMachineFollowsItsShell(t *testing.T) {
	const path = `C:\Temp\a b&calc.png`
	for _, c := range []struct {
		pane proto.Pane
		want string
	}{
		{proto.Pane{ID: "p1", Shell: "cmd.exe"}, `"C:\Temp\a b&calc.png"`},
		{proto.Pane{ID: "p1", Shell: "pwsh.exe"}, `'C:\Temp\a b&calc.png'`},
		{proto.Pane{ID: "p1", Shell: "pwsh.exe", Process: "cmd.exe", Running: true}, `"C:\Temp\a b&calc.png"`},
		{proto.Pane{ID: "p1"}, `"C:\Temp\a b&calc.png"`},
	} {
		a := pasteApp(&host{name: "box", info: proto.HostInfo{OS: "windows"}}, c.pane)
		if text, _ := a.quoteFor("p1", path); text != c.want {
			t.Errorf("ASSERTION: a pane with %+v gets %s, want %s", c.pane, text, c.want)
		}
	}
}

// TestPasteDoesNotTrustThePaneTitle pastes in panes whose record names the
// wrong shell: a title that is the name of a folder or that a program printed,
// and a session shell that runs another shell. The text must read back as the
// file name in every shell.
func TestPasteDoesNotTrustThePaneTitle(t *testing.T) {
	name := `notes \ ";touch PROBE;#.txt`
	for _, p := range []proto.Pane{
		{ID: "p1", Shell: "fish", Process: "bash"},
		{ID: "p1", Shell: "bash", Process: "fish"},
		{ID: "p1", Shell: "fish", Agent: "claude-code"},
		{ID: "p1", Shell: "bash", Process: "fish", Running: true, Agent: "claude-code"},
	} {
		text, ok := pasteApp(nil, p).quoteFor("p1", name)
		if !ok {
			t.Fatalf("refused %q", name)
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

// TestAnAgentPaneTakesANameWithQuotes: no shell reads the prompt of an agent.
func TestAnAgentPaneTakesANameWithQuotes(t *testing.T) {
	a := pasteApp(nil, proto.Pane{ID: "p1", Shell: "fish", Process: "claude", Running: true, Agent: "claude-code"})
	if text, _ := a.quoteFor("p1", "/home/user/what's up!.png"); text != `"/home/user/what's up!.png"` {
		t.Errorf("ASSERTION: the agent gets %q (%s)", text, a.lastToast)
	}
}
