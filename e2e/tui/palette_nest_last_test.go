package tuie2e

import (
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestPaletteReachesNestModeAndTheLastWindow (discussions #2685 and #2686):
// the palette finds nest mode and the last window by plain words, and the
// leader followed by l goes to the last window as tmux's prefix l does.
//
//  1. Focus walks over three panes by the focus-window CLI, so the last
//     window is the middle one.
//  2. The palette row "Go to the last window", found by "last window", moves
//     focus back to it. The daemon's focus is read, not the screen.
//  3. ctrl+b l moves focus back again.
//  4. The palette row "Nest mode", found by "nest", turns nest mode on: the
//     dock says NEST F12. F12 turns it off.
//
// Frames "1-last-window-row" and "2-nest-row" show the two rows.
//
// NEGATIVE CONTROL (NEGATIVE_CONTROLS.md, "The palette reaches nest mode and
// the last window"): without the two palette rows the palette never lists
// them and steps 2 and 4 fail. Without the prefix l default step 3 fails,
// because focus does not move.
func TestPaletteReachesNestModeAndTheLastWindow(t *testing.T) {
	const sess = "palnest"
	term, base := tiledPanes(t, sess, "", 3)
	t.Cleanup(func() { killDaemonNow(t, base) })
	dir := artifactDir(t)

	layout, cur := focusedLayout(t, base, sess)
	if len(layout) != 3 || cur == "" {
		t.Fatalf("setup laid out %d panes with focus %q, want 3 and a focused pane", len(layout), cur)
	}
	ids := []string{layout[0].ID, layout[1].ID, layout[2].ID}
	for _, id := range ids {
		if id == cur {
			continue
		}
		out, err := tuiosCLI(t, base, "focus-window", "--session", sess, id)
		if err != nil {
			t.Fatalf("focus-window %s: %v: %s", id[:8], err, out)
		}
		cur = waitFocusChange(t, base, sess, cur)
	}
	if cur != ids[2] {
		out, err := tuiosCLI(t, base, "focus-window", "--session", sess, ids[2])
		if err != nil {
			t.Fatalf("focus-window %s: %v: %s", ids[2][:8], err, out)
		}
		cur = waitFocusChange(t, base, sess, cur)
	}
	_, last := focusedLayout(t, base, sess)
	if last != ids[2] {
		t.Fatalf("setup: focus is on %s, want %s", last[:8], ids[2][:8])
	}

	openPaletteRowShot(t, term, dir, "last window", "Go to the last window", "1-last-window-row")
	prev := waitFocusChange(t, base, sess, ids[2])
	if prev == ids[2] {
		t.Fatalf("ASSERTION: the palette row did not move focus\n%s", term.Snapshot())
	}

	sendKeys(t, term, tuitest.Ctrl('b'), "l")
	if got := waitFocusChange(t, base, sess, prev); got != ids[2] {
		t.Fatalf("ASSERTION: ctrl+b l moved focus to %s, want the last window %s\n%s", got[:8], ids[2][:8], term.Snapshot())
	}

	openPaletteRowShot(t, term, dir, "nest", "Nest mode", "2-nest-row")
	if err := term.WaitFor(dockNested, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the palette row did not turn nest mode on: %v\n%s", err, term.Snapshot())
	}
	saveArtifact(t, term, dir, "3-nested")
	sendKeys(t, term, tuitest.F12)
	if err := term.WaitFor(func(s tuitest.Screen) bool { return !dockNested(s) }, uiTimeout); err != nil {
		t.Fatalf("F12 did not turn nest mode off: %v\n%s", err, term.Snapshot())
	}
}

func openPaletteRowShot(t *testing.T, term *tuitest.Terminal, dir, query, row, frame string) {
	t.Helper()
	sendKeys(t, term, tuitest.Ctrl('b'), "P")
	waitPaletteOpen(t, term, "for "+row)
	if err := term.Type(query); err != nil {
		t.Fatal(err)
	}
	if err := term.WaitForText(row, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the palette never listed %q for %q: %v\n%s", row, query, err, term.Snapshot())
	}
	saveArtifact(t, term, dir, frame)
	sendKeys(t, term, tuitest.Enter)
	waitPaletteClosed(t, term, "after "+row)
}
