package tuie2e

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

const tourFirst = "The first five minutes"

func startTour(t *testing.T, term *tuitest.Terminal, name string) {
	t.Helper()
	sendKeys(t, term, tuitest.Ctrl('p'))
	waitText(t, term, "the command palette", paletteTitle)
	sendKeys(t, term, strings.ToLower(name))
	waitText(t, term, "the entry of the tour", "Show me around: "+strings.ToLower(name[:1])+name[1:])
	sendKeys(t, term, tuitest.Enter)
	waitGone(t, term, "the palette after enter", paletteTitle)
}

// TestTourWaitsForTheRealThing walks the first tour in a real client.
//
//   - The card shows the keys the person has, also a key they set themselves.
//   - The split step goes on by itself when the split happened, and not for a
//     key that did nothing. The move step goes on when the focus moved.
//   - Esc ends the tour, and the panes the person opened stay.
//
// How this could pass wrongly: the tour could go on by a timer, so the test
// types into the pane first and the step must still be there.
func TestTourWaitsForTheRealThing(t *testing.T) {
	base := t.TempDir()
	writeConfig(t, base, "[startup]\ndaemon = true\ntiled = true\n[keybindings.prefix_mode]\nsplit_vertical = [\";\"]\n")
	term := startIn(t, base, startOpts{cols: 120, rows: 34})
	waitBoot(t, term)
	newWindow(t, term)
	dir := artifactDir(t)

	startTour(t, term, tourFirst)
	waitText(t, term, "the first step", "This is a pane", "Next", "Skip")
	saveArtifact(t, term, dir, "1-pane")
	sendKeys(t, term, tuitest.Enter)
	waitText(t, term, "the split step with the key of the person", "Split it", "Ctrl+b", " ; ")
	saveArtifact(t, term, dir, "2-split")

	sendKeys(t, term, "z")
	if err := term.WaitStable(uiTimeout); err != nil {
		t.Fatal(err)
	}
	waitText(t, term, "the split step after a key that splits nothing", "Split it")

	sendKeys(t, term, tuitest.Ctrl('b'), ";")
	waitText(t, term, "the step after the split", "Move between panes")
	saveArtifact(t, term, dir, "3-move")
	sendKeys(t, term, tuitest.Ctrl('b'), tuitest.Left)
	waitText(t, term, "the step after the move", "The dock")
	saveArtifact(t, term, dir, "4-dock")

	sendKeys(t, term, tuitest.Esc)
	waitGone(t, term, "the tour after esc", "Skip")
	waitUntil(t, "ASSERTION: the two panes stay", uiTimeout, func() (bool, string) {
		s := term.Screen().Text()
		return strings.Contains(s, "1:2"), s
	})
}
