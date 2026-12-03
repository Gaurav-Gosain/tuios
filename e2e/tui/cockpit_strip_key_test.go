package tuie2e

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestCockpitStripKeyHidesList checks that \ hides the list column of the
// agents view and shows the strip, for a fleet whose chips do not fit on one
// row and with a folded group. \ again shows the column. Before the fix the
// strip was refused in both cases, so \ changed nothing on the screen.
//
// Negative control, recorded in NEGATIVE_CONTROLS.md: with the strip refused
// again when its chips do not fit, the strip check fails.
func TestCockpitStripKeyHidesList(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	useShippedLooks(base)
	names := []string{"s1", "s2", "s3", "s4", "s5", "s6"}
	for _, s := range names {
		if out, err := tuiosCLI(t, base, "new", s, "--detach"); err != nil {
			t.Fatalf("create session %s: %v\n%s", s, err, out)
		}
		w := "release-notes-writer-for-the-docs-" + s
		if out, err := tuiosCLI(t, base, "new-window", w, "-s", s, "--", "/bin/sh", "-c", "echo ready-"+s+"; sleep 900"); err != nil {
			t.Fatalf("open the pane of %s: %v\n%s", s, err, out)
		}
		state := "idle"
		if s > "s3" {
			state = "working"
		}
		if out, err := tuiosCLI(t, base, "set-agent-state", state, "-s", s, "-w", w, "--harness", "claude-code"); err != nil {
			t.Fatalf("report %s: %v\n%s", s, err, out)
		}
	}
	term := startIn(t, base, startOpts{args: []string{"attach", "s1"}, cols: 200, rows: 50, shippedLooks: true,
		env: []string{"TERM=xterm-256color", "COLORTERM=truecolor", "TUIOS_KITTY_GRAPHICS=0"}})
	if err := term.WaitFor(func(s tuitest.Screen) bool { return strings.Contains(s.Text(), "ready-s1") }, bootTimeout); err != nil {
		t.Fatalf("client never showed the pane: %v\n%s", err, term.Snapshot())
	}
	windowManagementMode(t, term)
	if err := term.SendKeys(tuitest.Ctrl('b'), "i"); err != nil {
		t.Fatal(err)
	}
	heads := func(s tuitest.Screen) int {
		n := 0
		for _, h := range []string{"Idle  3  ", "Working  3  "} {
			if lineWith(s, h) >= 0 {
				n++
			}
		}
		return n
	}
	column := func(s tuitest.Screen) bool {
		return heads(s) > 0 && strings.Contains(s.Text(), `\ strip`)
	}
	strip := func(s tuitest.Screen) bool {
		r := lineWith(s, "release-notes")
		return r >= 0 && heads(s) == 0 && strings.Contains(s.Line(r), "+") && strings.Contains(s.Text(), `\ list`)
	}
	wait := func(what string, cond func(tuitest.Screen) bool) {
		t.Helper()
		if err := term.WaitFor(cond, uiTimeout); err != nil {
			t.Fatalf("ASSERTION: %s: %v\n%s", what, err, term.Snapshot())
		}
	}
	press := func() {
		t.Helper()
		if err := term.SendKeys(`\`); err != nil {
			t.Fatal(err)
		}
	}
	wait("six agents at 200x50 are not in the list column", column)
	saveCockpitFrames(t, term, "strip-key-column")
	press()
	wait(`\ did not hide the list column of six agents whose chips do not fit`, strip)
	saveCockpitFrames(t, term, "strip-key-strip")
	press()
	wait(`\ did not show the list column again`, column)
	if err := term.SendKeys("F"); err != nil {
		t.Fatal(err)
	}
	wait("F did not fold the group", func(s tuitest.Screen) bool {
		return lineWith(s, "Idle  3  ○ ○ ○") >= 0 && column(s)
	})
	press()
	wait(`\ did not hide the list column with a folded group`, func(s tuitest.Screen) bool {
		return heads(s) == 0 && lineWith(s, "release-notes") >= 0 && strings.Contains(s.Text(), `\ list`)
	})
	saveCockpitFrames(t, term, "strip-key-folded")
	alive(t, term, "after the strip key")
}
