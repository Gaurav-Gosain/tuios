package tuie2e

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestNavigatorClosesTheSelectedRow is #2655: x in the navigator closes the
// row under the cursor through the close dialog, which asks first. A pane of
// the attached session goes first, then another session.
//
// How it could pass wrongly, written down first:
//   - x could close the focused pane instead of the selected one. The pane
//     closed is spare, which never has the focus, and the check reads that
//     spare is gone and the other pane stays.
//   - The close could skip the dialog. Each step waits for the question
//     before it answers.
//
// Negative control: with x unbound in the navigator, the dialog never opens,
// and the test fails at "x on the spare row".
func TestNavigatorClosesTheSelectedRow(t *testing.T) {
	base, _ := navigatorSessions(t)
	if o, err := tuiosCLI(t, base, "new-window", "spare", "-s", "home", "--no-focus"); err != nil {
		t.Fatalf("new-window spare: %v\n%s", err, o)
	}
	term := attachIn(t, base, "home", startOpts{cols: 140, rows: 40})
	waitWindowCount(t, term, 2, "home has two panes")
	dir := artifactDir(t)

	openNavigator(t, term, "home", "work")
	sendKeys(t, term, "/")
	if err := term.SendKeys("spare"); err != nil {
		t.Fatalf("type the query: %v", err)
	}
	waitScreen(t, term, "the search never found spare", "spare")
	sendKeys(t, term, tuitest.Esc, "x")
	if err := term.WaitForText(closeQuestion+"spare", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: x on the spare row did not ask to close spare: %v\n%s", err, term.Snapshot())
	}
	saveArtifact(t, term, dir, "close-pane-asks")
	sendKeys(t, term, tuitest.Down, tuitest.Enter)
	waitWindowCount(t, term, 1, "the dialog closes spare")
	out, err := tuiosCLI(t, base, "list-windows", "-s", "home")
	if err != nil || strings.Contains(out, "spare") {
		t.Fatalf("ASSERTION: spare is still in home (err %v):\n%s", err, out)
	}

	openNavigator(t, term, "work")
	sendKeys(t, term, "G", "x")
	if err := term.WaitForText("work?", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: x on the work row did not ask to close work: %v\n%s", err, term.Snapshot())
	}
	saveArtifact(t, term, dir, "close-session-asks")
	sendKeys(t, term, tuitest.Down, tuitest.Enter)
	gone := func(rows []lsRow) bool {
		for _, r := range rows {
			if r.Name == "work" {
				return false
			}
		}
		return true
	}
	if !gone(waitForRows(t, base, gone)) {
		t.Fatalf("ASSERTION: the work session is still there\n%s", term.Snapshot())
	}
	waitWindowCount(t, term, 1, "home keeps its pane")
}
