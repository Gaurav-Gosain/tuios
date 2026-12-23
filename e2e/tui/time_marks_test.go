package tuie2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

var (
	timeMarkCommand = regexp.MustCompile(`(\d\d:\d\d:\d\d) · 1\.\ds · exit 1`)
	timeMarkPrompt  = regexp.MustCompile(`\d\d:\d\d:\d\d · prompt`)
	timeMarkDone    = regexp.MustCompile(`\d\d:\d\d:\d\d · done · \d`)
	timeMarkAny     = regexp.MustCompile(`\d\d:\d\d:\d\d · `)
	timeMarkHover   = regexp.MustCompile(`(Mon|Tue|Wed|Thu|Fri|Sat|Sun) \d{1,2} \w{3} \d\d:\d\d:\d\d \(just now\)`)
)

// TestTimeMarksShowWhenCommandsAndTurnsRan turns on the time marks with the
// toggle_time_marks key (prefix t m) in a daemon session and reads the times
// off the screen.
//
// How this could pass wrongly, written down first:
//   - The label could show the time the view was turned on, or the client's
//     parse time. The client detaches and attaches again, and the label must
//     show the same time as before.
//   - A label could sit on the wrong line. It must be on the row of the
//     command's prompt.
//   - Every prompt could get a label. An empty prompt (enter alone) must get
//     none, so exactly one command label shows.
//   - The view could be on before the key. No time shows before it.
//   - Agent turns could be read from the client only. They come from
//     set-agent-state, which only the daemon sees.
//
// NEGATIVE CONTROL: with the time-marks verb handler returning no marks, the
// first wait times out ("no command time after prefix t m").
func TestTimeMarksShowWhenCommandsAndTurnsRan(t *testing.T) {
	rc := filepath.Join(t.TempDir(), "markedrc")
	if err := os.WriteFile(rc, []byte(markedRC+"printf '\\033[H\\033[2J'\necho BASH$((40+2))READY\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	term, base := attachClientBaseOut(t, nil)
	art := artifactDir(t)
	t.Cleanup(func() {
		if t.Failed() {
			copyLastFrame(t, term, art, "failed")
		}
	})
	renameWindow(t, term, "TIMED")
	pause(t, "the key that closed a dialog is used up for a moment", answerSettle)
	enterTerminalMode(t, term)
	runInShell(t, term, "exec bash --noprofile --rcfile "+rc+" -i", "BASH42READY", uiTimeout)
	runInShell(t, term, "sleep 1.2; echo SLEPT$((1+1)); false", "SLEPT2", uiTimeout)
	if err := term.SendKeys(tuitest.Enter); err != nil {
		t.Fatalf("send enter: %v", err)
	}
	runInShell(t, term, "echo AFTER$((2+3))", "AFTER5", uiTimeout)
	if timeMarkAny.MatchString(term.Snapshot()) {
		t.Fatalf("a time shows before the key:\n%s", term.Snapshot())
	}

	leaderKey(t, term, "t")
	if err := term.SendKeys("m"); err != nil {
		t.Fatalf("send m: %v", err)
	}
	var first string
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		m := timeMarkCommand.FindStringSubmatch(s.Text())
		if m != nil {
			first = m[1]
		}
		return m != nil
	}, uiTimeout); err != nil {
		t.Fatalf("no command time after prefix t m: %v\n%s", err, term.Snapshot())
	}
	snap := term.Screen()
	_, labelRow, ok := findOnGrid(snap, first)
	if !ok {
		t.Fatalf("the label is not on the grid:\n%s", term.Snapshot())
	}
	if _, cmdRow, ok := findOnGrid(snap, "sleep 1.2"); !ok || cmdRow != labelRow {
		t.Fatalf("the label is on row %d, the command on row %d:\n%s", labelRow, cmdRow, term.Snapshot())
	}
	if n := len(timeMarkAny.FindAllString(snap.Text(), -1)); n != 2 {
		t.Fatalf("want 2 labels (sleep and echo AFTER), got %d; the empty prompt must have none:\n%s", n, term.Snapshot())
	}
	copyLastFrame(t, term, art, "command-times")

	col, row, _ := findOnGrid(snap, first)
	mouseHover(t, term, col+2, row)
	if err := term.WaitFor(func(s tuitest.Screen) bool { return timeMarkHover.MatchString(s.Text()) }, uiTimeout); err != nil {
		t.Fatalf("no date on hover: %v\n%s", err, term.Snapshot())
	}
	copyLastFrame(t, term, art, "hover-date")
	mouseHover(t, term, 2, 2)

	if out, err := tuiosCLI(t, base, "set-agent-state", "working", "-s", "e2e-ctrlp", "-w", "TIMED"); err != nil {
		t.Fatalf("set-agent-state working: %v\n%s", err, out)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool { return timeMarkPrompt.MatchString(s.Text()) }, uiTimeout); err != nil {
		t.Fatalf("no prompt time after the turn started: %v\n%s", err, term.Snapshot())
	}
	runInShell(t, term, "echo TURN$((2+2))", "TURN4", uiTimeout)
	if out, err := tuiosCLI(t, base, "set-agent-state", "idle", "-s", "e2e-ctrlp", "-w", "TIMED"); err != nil {
		t.Fatalf("set-agent-state idle: %v\n%s", err, out)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool { return timeMarkDone.MatchString(s.Text()) }, uiTimeout); err != nil {
		t.Fatalf("no done time after the turn finished: %v\n%s", err, term.Snapshot())
	}
	copyLastFrame(t, term, art, "agent-turn")

	leaveTerminalMode(t, term)
	leaderKey(t, term, "d")
	_, _ = term.WaitExit(uiTimeout)

	again := startIn(t, base, startOpts{args: []string{"attach", "e2e-ctrlp"}})
	if err := again.WaitForText("AFTER5", bootTimeout); err != nil {
		t.Fatalf("the second client never showed the pane: %v\n%s", err, again.Snapshot())
	}
	leaderKey(t, again, "t")
	if err := again.SendKeys("m"); err != nil {
		t.Fatalf("send m: %v", err)
	}
	if err := again.WaitFor(func(s tuitest.Screen) bool {
		m := timeMarkCommand.FindStringSubmatch(s.Text())
		return m != nil && m[1] == first
	}, uiTimeout); err != nil {
		t.Fatalf("after attaching again the command time is not %s: %v\n%s", first, err, again.Snapshot())
	}
	if !strings.Contains(again.Snapshot(), "· done ·") {
		t.Fatalf("the agent turn time is gone after attaching again:\n%s", again.Snapshot())
	}
	copyLastFrame(t, again, art, "after-reattach")
	alive(t, again, "after the time marks")
}
