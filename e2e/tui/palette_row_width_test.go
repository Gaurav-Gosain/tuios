package tuie2e

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

const longPaletteRow = "New worktree: a branch and a session in this pane's repository"

func paletteRowClient(t *testing.T, cols int) *tuitest.Terminal {
	t.Helper()
	base := t.TempDir()
	killDaemon(t, base)
	useShippedLooks(base)
	writeConfig(t, base, "[startup]\ntiled = true\n[appearance]\nmotion = \"none\"\n")
	if out, err := tuiosCLI(t, base, "new", "e2e-rows", "--detach"); err != nil {
		t.Fatalf("create session: %v\n%s", err, out)
	}
	term := startIn(t, base, startOpts{args: []string{"attach", "e2e-rows"}, cols: cols, rows: 30, shippedLooks: true,
		env: []string{"TERM=xterm-256color", "COLORTERM=truecolor"}})
	if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 1 }, bootTimeout); err != nil {
		t.Fatalf("client never attached: %v\n%s", err, term.Snapshot())
	}
	if err := term.WaitStable(uiTimeout); err != nil {
		t.Fatalf("screen never settled: %v", err)
	}
	return term
}

func paletteRowLine(t *testing.T, term *tuitest.Terminal, query string) string {
	t.Helper()
	if err := term.SendKeys(legacyCtrlP); err != nil {
		t.Fatalf("open the palette: %v", err)
	}
	waitPaletteOpen(t, term, "for the row check")
	if err := term.SendKeys(query); err != nil {
		t.Fatalf("type the query: %v", err)
	}
	if err := term.WaitForText("New worktree", uiTimeout); err != nil {
		t.Fatalf("no palette row shows the worktree action: %v\n%s", err, term.Snapshot())
	}
	if err := term.WaitStable(uiTimeout); err != nil {
		t.Fatalf("the palette never settled: %v", err)
	}
	for line := range strings.SplitSeq(term.Screen().Text(), "\n") {
		if strings.Contains(line, "New worktree") {
			return line
		}
	}
	t.Fatalf("no palette row shows the worktree action\n%s", term.Snapshot())
	return ""
}

// TestPaletteRowsUseTheirRoom holds the command palette to its width rule:
// a row is cut short only where the screen ends, not at a fixed width.
//
//   - On a 120 column screen the longest action name, with its shortcut and
//     category, shows in full on one row.
//   - On a 72 column screen the same row is cut, with an ellipsis, and the
//     cut is at the edge: two spaces part the ellipsis from the shortcut, and
//     the shortcut and the category still show.
//
// How this could pass wrongly, written down first:
//   - The wide check could find the name on some other line, such as the
//     query echo. The query is a single word of the name, and the row is
//     found by its first words and must also hold the shortcut.
//   - A palette that grows past the screen could show the whole name with
//     its right part off screen. The narrow run is the control: the shortcut
//     has to be on the same row.
func TestPaletteRowsUseTheirRoom(t *testing.T) {
	t.Run("wide", func(t *testing.T) {
		term := paletteRowClient(t, 120)
		dir := artifactDir(t)
		line := paletteRowLine(t, term, "worktree")
		saveArtifact(t, term, dir, "wide")
		savePNG(t, term.Screen(), hostPalette(t, ""), dir, "wide")
		if !strings.Contains(line, longPaletteRow) {
			t.Fatalf("on a 120 column screen the row is cut short:\n%q", line)
		}
		if !strings.Contains(line, "prefix+") || strings.Contains(line, "…") {
			t.Fatalf("the row lost its shortcut or still holds an ellipsis:\n%q", line)
		}
	})
	t.Run("narrow", func(t *testing.T) {
		term := paletteRowClient(t, 72)
		dir := artifactDir(t)
		line := paletteRowLine(t, term, "worktree")
		saveArtifact(t, term, dir, "narrow")
		savePNG(t, term.Screen(), hostPalette(t, ""), dir, "narrow")
		if strings.Contains(line, longPaletteRow) {
			t.Fatalf("on a 72 column screen the whole name fits, so this run cannot see a cut:\n%q", line)
		}
		if !strings.Contains(line, "…  prefix+") {
			t.Fatalf("the cut row does not end two spaces before its shortcut:\n%q", line)
		}
		if !strings.Contains(line, "Session") {
			t.Fatalf("the cut row lost its category:\n%q", line)
		}
	})
}
