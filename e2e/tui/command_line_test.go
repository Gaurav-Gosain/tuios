package tuie2e

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

type cmdlineRow struct {
	ID      string `json:"window_id"`
	Name    string `json:"display_name"`
	Focused bool   `json:"focused"`
	Scratch bool   `json:"scratch"`
}

func cmdlineRows(t *testing.T, base, sess string) []cmdlineRow {
	t.Helper()
	out, err := tuiosCLI(t, base, "list-windows", "--json", "--session", sess)
	if err != nil {
		return nil
	}
	var res struct {
		Windows []cmdlineRow `json:"windows"`
	}
	if json.Unmarshal([]byte(out), &res) != nil {
		return nil
	}
	return res.Windows
}

func cmdlineFocused(t *testing.T, base, sess string) cmdlineRow {
	t.Helper()
	for _, w := range cmdlineRows(t, base, sess) {
		if w.Focused {
			return w
		}
	}
	return cmdlineRow{}
}

const commandLineTitle = "Run a tuios command"

func waitCommandLineOpen(t *testing.T, term *tuitest.Terminal, when string) {
	t.Helper()
	if err := term.WaitForText(commandLineTitle, uiTimeout); err != nil {
		t.Fatalf("the command line did not open %s: %v\n%s", when, err, term.Snapshot())
	}
}

func waitCommandLineClosed(t *testing.T, term *tuitest.Terminal, when string) {
	t.Helper()
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return !strings.Contains(s.Text(), commandLineTitle)
	}, uiTimeout); err != nil {
		t.Fatalf("the command line did not close %s: %v\n%s", when, err, term.Snapshot())
	}
}

func runCommandLineKeys(t *testing.T, term *tuitest.Terminal, line string) {
	t.Helper()
	sendKeys(t, term, tuitest.Ctrl('b'), ":")
	waitCommandLineOpen(t, term, "after ctrl+b :")
	if err := term.Type(line); err != nil {
		t.Fatal(err)
	}
	if err := term.WaitForText("tuios "+cmdlineHead(line), uiTimeout); err != nil {
		t.Fatalf("the command line never showed the row for %q: %v\n%s", line, err, term.Snapshot())
	}
	sendKeys(t, term, tuitest.Enter)
	waitCommandLineClosed(t, term, "after running "+line)
}

// TestCommandLineRunsATuiosCommand (discussion #2689): ctrl+b : opens the
// palette with ":" typed, and the line after it runs as a tuios command in
// this session, as tmux's prefix : does.
//
//  1. ":new-window probe -- sh -c '...'" opens a window named probe that runs
//     the command, and the new window takes the focus.
//  2. A command that does not exist shows tuios's error on the dock.
//  3. ctrl+b : with nothing typed lists the lines run before, newest first.
//  4. From terminal mode, ":new-window shellA" gives the keyboard to the new
//     window, as ctrl+b c does: typed text reaches its shell.
//  5. "tuios new-window shellB" typed in the scratch terminal focuses the new
//     window and the keyboard stays in terminal mode: typed text reaches it.
//     Before, the scratch terminal closed and gave back the mode from before
//     it opened, so the keys went to the window manager.
//
// Frames "1-typed", "2-ran", "3-error" and "4-history".
//
// NEGATIVE CONTROL (NEGATIVE_CONTROLS.md, "The command line runs a tuios
// command"): without the prefix : default, step 1 fails because ctrl+b :
// opens no palette.
// Without the syncScratchView change, step 5 fails because the typed text
// never reaches shellB.
func TestCommandLineRunsATuiosCommand(t *testing.T) {
	const sess = "work"
	base := t.TempDir()
	term := startIn(t, base, startOpts{cols: 140, rows: 40, args: []string{"new", sess}})
	t.Cleanup(func() { killDaemonNow(t, base) })
	waitBoot(t, term)
	newWindow(t, term)
	waitWindowCount(t, term, 1, "setup")
	leaveTerminalMode(t, term)
	dir := artifactDir(t)

	line := "new-window probe -- sh -c 'echo PROBE-$((6*7)); exec sleep 300'"
	sendKeys(t, term, tuitest.Ctrl('b'), ":")
	waitCommandLineOpen(t, term, "after ctrl+b :")
	if err := term.Type(line); err != nil {
		t.Fatal(err)
	}
	if err := term.WaitForText("tuios "+cmdlineHead(line), uiTimeout); err != nil {
		t.Fatalf("ASSERTION: ctrl+b : did not open the command line with the typed row: %v\n%s", err, term.Snapshot())
	}
	saveArtifact(t, term, dir, "1-typed")
	sendKeys(t, term, tuitest.Enter)
	waitCommandLineClosed(t, term, "after enter on the command line")
	waitCmdlineFocus(t, base, sess, "probe")
	if err := term.WaitForText("PROBE-42", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the probe window does not show its command's output: %v\n%s", err, term.Snapshot())
	}
	saveArtifact(t, term, dir, "2-ran")

	runCommandLineKeys(t, term, "no-such-command")
	if err := term.WaitForText("unknown command", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the dock does not show the error of an unknown command: %v\n%s", err, term.Snapshot())
	}
	saveArtifact(t, term, dir, "3-error")

	sendKeys(t, term, tuitest.Ctrl('b'), ":")
	waitCommandLineOpen(t, term, "for the history")
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		txt := s.Text()
		a, b := strings.Index(txt, "tuios no-such-command"), strings.Index(txt, "tuios "+cmdlineHead(line))
		return a >= 0 && b > a
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the empty command line does not list the two lines, newest first: %v\n%s", err, term.Snapshot())
	}
	saveArtifact(t, term, dir, "4-history")
	sendKeys(t, term, tuitest.Esc)
	waitCommandLineClosed(t, term, "after the history")

	enterTerminalMode(t, term)
	runCommandLineKeys(t, term, "new-window shellA")
	if !typedReaches(t, term, base, sess, "shellA", "TYPEDA") {
		t.Fatalf("ASSERTION: after :new-window from terminal mode, typed text did not reach shellA\n%s", term.Snapshot())
	}

	leaveTerminalMode(t, term)
	toggleScratch(t, term)
	var scratch cmdlineRow
	waitUntil(t, "the scratch terminal never took the focus", uiTimeout, func() (bool, string) {
		scratch = cmdlineFocused(t, base, sess)
		return scratch.Scratch, scratch.Name
	})
	bin, err := filepath.Abs(tuiosBin)
	if err != nil {
		t.Fatal(err)
	}
	if out, err := tuiosCLI(t, base, "send-text", "--session", sess, "-w", scratch.ID, bin+" new-window shellB\n"); err != nil {
		t.Fatalf("type into the scratch terminal: %v: %s", err, out)
	}
	if !typedReaches(t, term, base, sess, "shellB", "TYPEDB") {
		t.Fatalf("ASSERTION: after tuios new-window in the scratch terminal, typed text did not reach shellB\n%s", term.Snapshot())
	}
}

func waitCmdlineFocus(t *testing.T, base, sess, name string) string {
	t.Helper()
	var id string
	waitUntil(t, name+" never took the focus", uiTimeout, func() (bool, string) {
		f := cmdlineFocused(t, base, sess)
		id = f.ID
		return f.Name == name, f.Name
	})
	return id
}

func typedReaches(t *testing.T, term *tuitest.Terminal, base, sess, name, marker string) bool {
	t.Helper()
	id := waitCmdlineFocus(t, base, sess, name)
	want := marker + "-6"
	waitUntil(t, name+" never showed a prompt", uiTimeout, func() (bool, string) {
		out, _ := tuiosCLI(t, base, "capture-pane", "--session", sess, "-w", id)
		return strings.Contains(out, "$"), out
	})
	if err := term.Type("echo " + marker + "-$((2*3))"); err != nil {
		t.Fatal(err)
	}
	sendKeys(t, term, tuitest.Enter)
	deadline := time.Now().Add(scaled(uiTimeout))
	pace := newPollPace(pollMax)
	for time.Now().Before(deadline) {
		out, _ := tuiosCLI(t, base, "capture-pane", "--session", sess, "-w", id)
		if strings.Contains(out, want) {
			return true
		}
		pace.waitUntil(deadline)
	}
	return false
}

func cmdlineHead(line string) string { return line[:min(len(line), 20)] }
