package tuie2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
	"tuios.dev/shot"
)

const slowCmdRC = `PS1='$ \[\e]133;B\a\]'
PS0='\e]133;C\a'
PROMPT_COMMAND='printf "\e]133;D;%s\a" "$?"; printf "\e]133;A\a"'
`

func commandItems(t *testing.T, base, window string) []string {
	t.Helper()
	out, err := tuiosCLI(t, base, "list-attention", "--json")
	if err != nil {
		t.Fatalf("list-attention: %v\n%s", err, out)
	}
	var res struct {
		Items []struct {
			Kind    string `json:"kind"`
			Window  string `json:"window"`
			Summary string `json:"summary"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("list-attention: %v\n%s", err, out)
	}
	var got []string
	for _, it := range res.Items {
		if it.Kind == "command" && it.Window == window {
			got = append(got, it.Summary)
		}
	}
	return got
}

// TestSlowCommandTellsTheUserWhenItEnds runs commands in a pane the person
// does not look at, with [shell] slow_command_seconds lowered to 1.
//
// How this could fail, and what each step checks:
//   - full-screen: a command that spends its run on the alternate screen,
//     as vim or less do, must not count. It must not reach the panel.
//   - fast: a command under the threshold must not count.
//   - toast: sleep 2 must show "sleep 2 finished in" in the attached client.
//     The frame is slow-command-toast.png.
//   - Inbox: the same command must open one command item for its pane.
//   - failure: a command that exits 3 must say "exit 3" in the panel.
//   - panel: leader t C must list the slow commands, newest first, and not
//     the full-screen or the fast one. The frame is slow-commands-panel.png.
//   - go to pane: enter must focus the pane, and the focus must close the
//     Inbox item.
//
// Negative control: with noteCommandFinished cut from the daemon's event
// sink, no toast shows and the toast step fails at its first wait.
func TestSlowCommandTellsTheUserWhenItEnds(t *testing.T) {
	const sess = "e2e-ctrlp"
	base := t.TempDir()
	writeConfig(t, base, "[shell]\nslow_command_seconds = 1\n")
	rc := filepath.Join(base, "slowrc")
	if err := os.WriteFile(rc, []byte(slowCmdRC), 0o644); err != nil {
		t.Fatal(err)
	}
	term := attachClientIn(t, base, nil)
	home := focusedWindowID(t, base, sess)
	cli := func(args ...string) string {
		t.Helper()
		out, err := tuiosCLI(t, base, args...)
		if err != nil {
			t.Fatalf("tuios %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return out
	}
	cli("new-window", "-s", sess, "build", "--", "bash", "--noprofile", "--rcfile", rc, "-i")
	build := windowIDByName(t, base, sess, "build")
	cli("focus-window", "-s", sess, home)
	waitUntil(t, "the focus goes back to the first pane", uiTimeout, func() (bool, string) {
		got := focusedWindowID(t, base, sess)
		return got == home, "focused " + got
	})
	run := func(cmd string) {
		t.Helper()
		cli("run", "-s", sess, "-w", "build", "--timeout", "20000", "--", cmd)
	}

	run("printf '\\033[?1049h'; sleep 2; printf '\\033[?1049l'")
	run("true")
	run("sleep 2")
	if err := term.WaitForText("sleep 2 finished in", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: no toast for a slow command in a pane nobody looks at: %v\n%s", err, term.Snapshot())
	}
	savePNG(t, term.Screen(), shot.XTermPalette(), artifactDir(t), "slow-command-toast")
	if got := commandItems(t, base, build); len(got) != 1 || !strings.HasPrefix(got[0], "sleep 2 finished in") {
		t.Fatalf("ASSERTION: the Inbox has %q for the pane, want one sleep 2 item", got)
	}

	if out, err := tuiosCLI(t, base, "run", "-s", sess, "-w", "build", "--timeout", "20000", "--", "sh -c 'sleep 2; exit 3'"); err == nil {
		t.Fatalf("run of a command that exits 3 did not fail:\n%s", out)
	}
	waitUntil(t, "the Inbox item says the command failed", uiTimeout, func() (bool, string) {
		got := commandItems(t, base, build)
		return len(got) == 1 && strings.Contains(got[0], "failed after") && strings.HasSuffix(got[0], "exit 3"), strings.Join(got, " | ")
	})

	prefix(t, term, "t")
	if err := term.WaitForText("Slow commands", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the window menu has no Slow commands row: %v\n%s", err, term.Snapshot())
	}
	sendKeys(t, term, "C")
	waitPortsLine(t, term, "the panel lists the failed command", "sh -c 'sleep 2; exit 3'", "exit 3")
	waitPortsLine(t, term, "the panel lists sleep 2", "sleep 2 ", " ok ")
	screen := term.Screen()
	text := screen.Text()
	failed, slept := portsLine(screen, "sh -c 'sleep 2; exit 3'", "exit 3"), portsLine(screen, "sleep 2 ", " ok ")
	if failed == "" || slept == "" || strings.Index(text, failed) > strings.Index(text, slept) {
		t.Errorf("ASSERTION: the panel does not list the newest command first:\n%s", text)
	}
	var rows []string
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(line, " ago") {
			rows = append(rows, line)
		}
	}
	if listed := strings.Join(rows, "\n"); strings.Contains(listed, "1049") || strings.Contains(listed, "true ") {
		t.Errorf("ASSERTION: the panel lists the full-screen or the fast command:\n%s", text)
	}
	savePNG(t, term.Screen(), shot.XTermPalette(), artifactDir(t), "slow-commands-panel")

	sendKeys(t, term, tuitest.Enter)
	waitUntil(t, "enter focuses the pane of the command", uiTimeout, func() (bool, string) {
		got := focusedWindowID(t, base, sess)
		return got == build, "focused " + got
	})
	waitUntil(t, "the focus closes the Inbox item", uiTimeout, func() (bool, string) {
		got := commandItems(t, base, build)
		return len(got) == 0, strings.Join(got, " | ")
	})
}
