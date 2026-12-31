package tuie2e

import (
	"fmt"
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
	dialogReady(t)
	sendKeys(t, term, tuitest.Down, tuitest.Enter)
	waitWindowCount(t, term, 1, "the dialog closes spare")
	out, err := tuiosCLI(t, base, "list-windows", "-s", "home")
	if err != nil || strings.Contains(out, "spare") {
		t.Fatalf("ASSERTION: spare is still in home (err %v):\n%s", err, out)
	}

	waitScreen(t, term, "the navigator did not stay open after the close", "Panes", "work")
	sendKeys(t, term, tuitest.Esc)
	waitScreen(t, term, "esc did not clear the search", "Press / to search")
	sendKeys(t, term, "G", "x")
	if err := term.WaitForText("work?", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: x on the work row did not ask to close work: %v\n%s", err, term.Snapshot())
	}
	saveArtifact(t, term, dir, "close-session-asks")
	dialogReady(t)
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

// TestNavigatorActionsComeBack is #3190: rename, close and cancel each come
// back to the navigator, for a session, a workspace and a pane of a session
// that this client is not attached to, and "." opens the menu of the row.
//
// How it could pass wrongly, written down first:
//   - A rename could land on the attached session. Each check reads the name
//     back from the work session through the CLI.
//   - The navigator could close and leave its text on the screen. Each step
//     after an action presses a navigator key and reads what it did.
//
// Negative control: with CloseNavigator back in NavigatorCloseSelected, the
// test fails at "cancel did not come back to the navigator". On the release
// before, r does nothing and "." does nothing.
func TestNavigatorActionsComeBack(t *testing.T) {
	base, logs := navigatorSessions(t)
	term := navClient(t, base, nil)
	dir := artifactDir(t)
	back := func(what string) {
		t.Helper()
		waitScreen(t, term, what+" did not come back to the navigator", "Navigator", "Press / to search")
	}
	rename := func(title, name string) {
		t.Helper()
		sendKeys(t, term, "r")
		waitScreen(t, term, "r opened no rename editor", title)
		saveArtifact(t, term, dir, "rename-"+name)
		sendKeys(t, term, tuitest.Ctrl('u'))
		if err := term.SendKeys(name); err != nil {
			t.Fatalf("type %s: %v", name, err)
		}
		sendKeys(t, term, tuitest.Enter)
		waitGone(t, term, title, title)
		waitScreen(t, term, "the navigator does not show the new name", "Navigator", name)
		back("rename")
	}

	openNavigator(t, term, "home", "work")
	sendKeys(t, term, "G", "x")
	waitScreen(t, term, "x asked nothing", "Close work?")
	sendKeys(t, term, tuitest.Esc)
	waitGone(t, term, "Close work?", "Close work?")
	back("cancel")

	sendKeys(t, term, ".")
	waitScreen(t, term, "the menu did not open", "Go to", "Rename", "Session color", "Kill session")
	saveArtifact(t, term, dir, "menu-session")
	sendKeys(t, term, tuitest.Esc)
	waitGone(t, term, "Session color", "Session color")
	back("closing the menu")

	rename("Rename session work", "builds")

	sendKeys(t, term, "l", "j")
	rename("Rename workspace 1 in builds", "deploy")
	if got := workspaceNameOf(t, base, "work", "1"); got != "deploy" {
		t.Errorf("workspace 1 of work is named %q, want deploy", got)
	}

	sendKeys(t, term, "G")
	waitScreen(t, term, "the cursor is not on logs", "builds › 1")
	sendKeys(t, term, ".")
	waitScreen(t, term, "the menu of a pane did not open", "Mark to move", "Close window")
	saveArtifact(t, term, dir, "menu-pane")
	sendKeys(t, term, tuitest.Esc)
	waitGone(t, term, "Mark to move", "Mark to move")
	rename("Rename pane in builds", "errors")
	if got := windowIDByName(t, base, "work", "errors"); got != logs {
		t.Errorf("errors is pane %s, want the logs pane %s", got, logs)
	}

	sendKeys(t, term, ".", "x")
	waitScreen(t, term, "x in the menu asked nothing", "Close window 'errors' in builds?")
	saveArtifact(t, term, dir, "close-pane-elsewhere")
	dialogReady(t)
	sendKeys(t, term, tuitest.Down, tuitest.Enter)
	waitUntil(t, "the errors pane is still in work", uiTimeout, func() (bool, string) {
		rows := moveListRows(t, base, "work")
		return len(rows) == 1 && rows[0].ID != logs, fmt.Sprint(rows)
	})
	back("close")
	if n := len(moveListRows(t, base, "home")); n != 1 {
		t.Errorf("home has %d panes, want its own one", n)
	}
	row, col := findText(t, term, "· deploy")
	mouseClick(t, term, col, row, tuitest.MouseRight, 0)
	waitScreen(t, term, "a right-click opened no menu", "Close workspace")
	sendKeys(t, term, tuitest.Esc)
	waitGone(t, term, "Close workspace", "Close workspace")
	sendKeys(t, term, "q")
	waitGone(t, term, "Press / to search", "Press / to search")
}
