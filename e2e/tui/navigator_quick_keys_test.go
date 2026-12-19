package tuie2e

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestNavigatorQuickKeyJumps is #2656: each of the first ten visible rows of
// the navigator shows a key, as tmux's choose-tree does, and the key goes to
// that row. The key read off the work row, pressed once, attaches the client
// to work.
//
// How it could pass wrongly, written down first:
//   - The key could move the cursor without going. The check reads the
//     attached session from tuios ls, not the cursor.
//   - Any digit could go to the first other session. home is listed first,
//     so the key of the work row is not 1, and a key that went to row 1 would
//     stay on home.
//
// Negative control: with the digits not handled in the navigator, the client
// stays on home and the test fails at "the key of the work row".
func TestNavigatorQuickKeyJumps(t *testing.T) {
	base, _ := navigatorSessions(t)
	term := navClient(t, base, nil)
	openNavigator(t, term, "work")
	saveArtifact(t, term, artifactDir(t), "quick-keys")

	key := ""
	for l := range strings.SplitSeq(term.Screen().Text(), "\n") {
		f := strings.Fields(strings.TrimLeft(navListRow(l), " ▎"))
		if len(f) >= 2 && len(f[0]) == 1 && strings.Contains("0123456789", f[0]) && f[1] == "work" {
			key = f[0]
			break
		}
	}
	if key == "" {
		t.Fatalf("ASSERTION: the work row shows no quick key\n%s", term.Snapshot())
	}
	if key == "1" {
		t.Fatalf("the work row is the first row, so its key proves nothing\n%s", term.Snapshot())
	}
	sendKeys(t, term, key)
	on := func(rows []lsRow) bool {
		for _, r := range rows {
			if r.Name == "work" && r.Attached {
				return true
			}
		}
		return false
	}
	if !on(waitForRows(t, base, on)) {
		t.Fatalf("ASSERTION: the key of the work row (%s) did not attach the client to work\n%s", key, term.Snapshot())
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool { return !strings.Contains(s.Text(), "Press / to search") }, uiTimeout); err != nil {
		t.Fatalf("the navigator stayed open after the jump: %v\n%s", err, term.Snapshot())
	}
}
