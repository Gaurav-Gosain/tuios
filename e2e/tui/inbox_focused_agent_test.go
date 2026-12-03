package tuie2e

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestInboxOpensOnTheFocusedAgent focuses the pane of one agent and presses
// ctrl+b i. The agents view opens with the cursor on that agent, also when
// its group is folded. From a pane with no agent, the cursor stays on the
// first row.
//
// How it could fail, written down first:
//   - The view could open on its first row, the agent that needs you, and not
//     on the agent of the focused pane. The person saw this.
//   - The focused agent could sit in a folded group. The cursor then has no
//     row to land on and goes to the first row.
//   - A pane with no agent could move the cursor to some other agent.
//
// How it could pass wrongly: bravo could be the first row anyway. alpha
// needs you, so its group comes first and the cursor of a plain open is on
// alpha. The last step checks that.
//
// Negative control: with handlePrefixInbox calling OpenInbox("") again, the
// cursor is on alpha and the first check fails.
func TestInboxOpensOnTheFocusedAgent(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	if out, err := tuiosCLI(t, base, "new", "home", "--detach"); err != nil {
		t.Fatalf("create session home: %v\n%s", err, out)
	}
	agents := []struct{ name, state, msg string }{
		{"alpha", "needs_input", "Should fib use int64?"},
		{"bravo", "working", ""},
	}
	for _, a := range agents {
		if out, err := tuiosCLI(t, base, "new-window", a.name, "-s", "home", "--", "/bin/sh", "-c", "sleep 900"); err != nil {
			t.Fatalf("open %s: %v\n%s", a.name, err, out)
		}
		args := []string{"set-agent-state", a.state, "-s", "home", "-w", a.name, "--harness", "claude-code"}
		if a.msg != "" {
			args = append(args, "-m", a.msg)
		}
		if out, err := tuiosCLI(t, base, args...); err != nil {
			t.Fatalf("report %s: %v\n%s", a.name, err, out)
		}
	}
	term := startIn(t, base, startOpts{args: []string{"attach", "home"}, cols: 160, rows: 44})
	if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 3 }, bootTimeout); err != nil {
		t.Fatalf("client never attached with three panes: %v\n%s", err, term.Snapshot())
	}
	windowManagementMode(t, term)

	focus := func(name string) {
		t.Helper()
		if out, err := tuiosCLI(t, base, "focus-window", "-s", "home", name); err != nil {
			t.Fatalf("focus %s: %v\n%s", name, err, out)
		}
	}
	open := func(want, when string) {
		t.Helper()
		sendKeys(t, term, tuitest.Ctrl('b'), "i")
		if err := term.WaitFor(func(s tuitest.Screen) bool {
			return strings.Contains(s.Text(), "Needs you") && strings.Contains(ckCursorRow(s), want)
		}, uiTimeout); err != nil {
			t.Fatalf("ASSERTION: %s, ctrl+b i did not open the agents view on %s (cursor %q): %v\n%s",
				when, want, ckCursorRow(term.Screen()), err, term.Snapshot())
		}
	}
	closeView := func() {
		t.Helper()
		sendKeys(t, term, tuitest.Esc)
		if err := term.WaitFor(func(s tuitest.Screen) bool { return !strings.Contains(s.Text(), "Needs you") }, uiTimeout); err != nil {
			t.Fatalf("esc did not close the agents view: %v\n%s", err, term.Snapshot())
		}
	}

	focus("bravo")
	open("bravo", "with the pane of bravo focused")
	saveFrame(t, term, "inbox-focused-agent")
	railShot(t, term, "inbox-focused-agent")

	sendKeys(t, term, "F")
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return !strings.Contains(fleetText(s), "bravo")
	}, uiTimeout); err != nil {
		t.Fatalf("F did not fold the group of bravo: %v\n%s", err, term.Snapshot())
	}
	closeView()
	open("bravo", "with the group of bravo folded")
	saveFrame(t, term, "inbox-focused-agent-folded")

	closeView()
	focus("0")
	open("alpha", "with a pane that runs no agent focused")
}

func fleetText(s tuitest.Screen) string {
	_, rows := s.Size()
	var b strings.Builder
	for r := range rows {
		b.WriteString(fleetCol(s, r))
		b.WriteByte('\n')
	}
	return b.String()
}
