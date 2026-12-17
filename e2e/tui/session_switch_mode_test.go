package tuie2e

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestSessionSwitchKeepsTheMode: next_session keeps the mode the person was
// in. From window management mode the client lands in window management mode
// on a session with a focused pane, and from terminal mode it lands in
// terminal mode.
//
// Negative control: with the ChooseMode(TerminalMode, ModeCauseRestore) call
// back in RestoreFromState, the first switch lands in terminal mode.
func TestSessionSwitchKeepsTheMode(t *testing.T) {
	base := t.TempDir()
	writeConfig(t, base, `
[keybindings.window_management]
next_session = ["alt+shift+n"]
`)
	killDaemon(t, base)
	for _, name := range []string{"alpha", "bravo"} {
		if out, err := tuiosCLI(t, base, "new", name, "--detach"); err != nil {
			t.Fatalf("create %s: %v: %s", name, err, out)
		}
	}
	term := startIn(t, base, startOpts{cols: 140, rows: 40, args: []string{"attach", "alpha"}})
	if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 1 }, bootTimeout); err != nil {
		t.Fatalf("client never attached to alpha: %v\n%s", err, term.Snapshot())
	}
	stays := func(want, after string) {
		t.Helper()
		for range 10 {
			if got := soleClientMode(term); got != want {
				t.Fatalf("ASSERTION: after %s the client is in mode %s, want %s\n%s", after, got, want, term.Snapshot())
			}
			time.Sleep(100 * time.Millisecond)
		}
	}

	windowManagementMode(t, term)
	if err := term.SendKeys(tuitest.Alt('N')); err != nil {
		t.Fatalf("send next_session: %v", err)
	}
	if err := term.WaitForText("Session: bravo", uiTimeout); err != nil {
		t.Fatalf("next_session never landed on bravo: %v\n%s", err, term.Snapshot())
	}
	stays("window_management", "a switch from window management mode")
	saveFrame(t, term, "switch-from-window-mode")

	enterTerminalMode(t, term)
	if err := term.SendKeys(tuitest.Alt('N')); err != nil {
		t.Fatalf("send next_session: %v", err)
	}
	if err := term.WaitForText("Session: alpha", uiTimeout); err != nil {
		t.Fatalf("next_session never landed on alpha: %v\n%s", err, term.Snapshot())
	}
	stays("terminal", "a switch from terminal mode")
	saveFrame(t, term, "switch-from-terminal-mode")
}
