package tuie2e

import (
	"strconv"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestPaletteMovesAPaneAndRenamesItsWorkspace is discussion #2657: the palette
// had rows to switch workspaces but none to move the focused pane to one or to
// rename one, so a search for either found nothing. Both rows run the actions
// the keys already run, and the outcome is read from the daemon.
//
// How this could pass wrongly, written down first:
//   - The search could match another row first, such as "Workspace 2" or
//     "Rename window". The pane would then stay on workspace 1, or no workspace
//     would get a name, and the daemon reads below fail.
//   - The client could show workspace 2 while the pane stays behind. The panes
//     on each workspace are read from the daemon as well as the shown one.
//   - The rename could go to the workspace the client showed before the move.
//     The name is read back for workspace 2, and workspace 1 must stay unnamed.
//
// A second pane stays on workspace 1, so the move empties no workspace and the
// daemon keeps the numbers as they are.
//
// Each search waits until its row is the selected one, so enter runs that row
// and not a row a part of the query matched first.
//
// Negative control: drop the "Move window to workspace" loop and the
// "Rename workspace" row from GetCommandPaletteItems, and this fails at the
// move search, which selects no such row.
func TestPaletteMovesAPaneAndRenamesItsWorkspace(t *testing.T) {
	const sess = "e2e-ctrlp"
	term, base := attachClientBase(t)
	dir := artifactDir(t)

	if out, err := tuiosCLI(t, base, "new-window", "-s", sess, "STAY", "--no-focus"); err != nil {
		t.Fatalf("open the second pane: %v\n%s", err, out)
	}
	waitPanesOn(t, term, base, sess, 1, 2, "the second pane")

	paletteSearch(t, term, "move pane to workspace 2", "Move window to workspace 2")
	saveArtifact(t, term, dir, "1-move-search")
	if err := term.SendKeys(tuitest.Enter); err != nil {
		t.Fatalf("run the move row: %v", err)
	}
	waitPaletteClosed(t, term, "after enter on the move row")
	waitShowing(t, base, sess, 2, "", term)
	waitPanesOn(t, term, base, sess, 2, 1, "the palette's move row")
	if n := panesOn(t, base, sess, 1); n != 1 {
		t.Fatalf("ASSERTION: workspace 1 has %d panes after the move, want 1\n%s", n, term.Snapshot())
	}
	saveArtifact(t, term, dir, "2-after-move")

	paletteSearch(t, term, "rename workspace", "Rename workspace")
	saveArtifact(t, term, dir, "3-rename-search")
	if err := term.SendKeys(tuitest.Enter); err != nil {
		t.Fatalf("run the rename row: %v", err)
	}
	if err := term.WaitForText("rename workspace 2", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the rename row did not open the editor on workspace 2: %v\n%s", err, term.Snapshot())
	}
	if err := term.SendKeys("zebra"); err != nil {
		t.Fatalf("type the name: %v", err)
	}
	if err := term.WaitForText("› zebra", uiTimeout); err != nil {
		t.Fatalf("the editor never showed the name: %v\n%s", err, term.Snapshot())
	}
	if err := term.SendKeys(tuitest.Enter); err != nil {
		t.Fatalf("commit the rename: %v", err)
	}
	waitUntil(t, "ASSERTION: the daemon holds the name zebra for workspace 2", uiTimeout, func() (bool, string) {
		got := workspaceNameIn(t, base, sess, 2)
		return got == "zebra", "workspace 2 is named " + strconv.Quote(got)
	})
	if got := workspaceNameIn(t, base, sess, 1); got != "" {
		t.Fatalf("ASSERTION: workspace 1 is named %q, want no name", got)
	}
	saveArtifact(t, term, dir, "4-after-rename")
	alive(t, term, "after the palette's move and rename rows")
}

func paletteSearch(t *testing.T, term *tuitest.Terminal, query, row string) {
	t.Helper()
	if err := term.SendKeys(legacyCtrlP); err != nil {
		t.Fatalf("open palette: %v", err)
	}
	waitPaletteOpen(t, term, "before the search "+query)
	if err := term.Type(query); err != nil {
		t.Fatalf("type %q: %v", query, err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return strings.Contains(s.Text(), "› "+row)
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the search %q does not select the %q row: %v\n%s", query, row, err, term.Snapshot())
	}
}
