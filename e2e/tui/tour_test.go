package tuie2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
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

// TestTourStepsGoOnWhenDone walks the steps a person does in the other tours,
// with the keys on the card. Each step goes on by itself. At the end the page,
// the copy mode and the scratch pane that the tour needed are closed.
//
// How this could pass wrongly: Enter would go on too, so no step here gets
// Enter while it waits, except the Enter that ends a search or runs a row of
// the palette. Those only count when the search or the layout changed.
func TestTourStepsGoOnWhenDone(t *testing.T) {
	type step struct {
		title string
		keys  []any
	}
	b := tuitest.Ctrl('b')
	for _, c := range []struct {
		id    string
		steps []step
		last  string
		gone  string
	}{
		{"workspaces", []step{
			{"Your workspaces", []any{tuitest.Enter}},
			{"Go and come back", []any{b, "w", "2", b, "w", "1"}},
			{"Take a pane with you", []any{tuitest.Enter}},
			{"Change the layout", []any{tuitest.Ctrl('p'), "layout: scrolling", tuitest.Enter}},
			{"The scrolling layout", []any{tuitest.Enter}},
			{"The scratch pane", []any{b, "g"}},
		}, "scratch", " scratch "},
		{"copy", []step{
			{"Copy mode", []any{b, "["}},
			{"Move around", []any{tuitest.Enter}},
			{"Find a word", []any{"/", "needle", tuitest.Enter}},
			{"Copy text", []any{"v", tuitest.Left, "y"}},
		}, "Or use the mouse", "COPY"},
		{"files", []step{
			{"The Files page", []any{tuitest.Enter}},
			{"Look at a file", []any{" "}},
			{"Open a second side", []any{"\\"}},
			{"Copy to the other side", []any{tuitest.Enter}},
		}, "Follow a copy", "sort name"},
		{"sessions", []step{
			{"Your session", []any{tuitest.Enter}},
			{"See your sessions", []any{b, "S"}},
			{"Go to a session", []any{tuitest.Enter}},
			{"Leave and come back", []any{tuitest.Enter}},
		}, "Add a machine", "Go to"},
	} {
		t.Run(c.id, func(t *testing.T) {
			base := t.TempDir()
			writeConfig(t, base, "[startup]\ndaemon = true\ntiled = true\n[appearance.selection]\ncopy_command = \"cat >/dev/null\"\n")
			term := startIn(t, base, startOpts{cols: 120, rows: 34, daemonDefault: true})
			waitBoot(t, term)
			newWindow(t, term)
			sendKeys(t, term, "i", "echo needle", tuitest.Enter)
			waitText(t, term, "the output of the pane", "needle")
			mustCLI(t, base, "tour", c.id)
			for _, s := range c.steps {
				waitText(t, term, "the step "+s.title, s.title)
				for _, k := range s.keys {
					sendKeys(t, term, k)
					if err := term.WaitStable(uiTimeout); err != nil {
						t.Fatal(err)
					}
				}
			}
			if c.id == "workspaces" {
				waitText(t, term, "scratch view", "─ scratch ─")
				sendKeys(t, term, b, "g")
				waitGone(t, term, "the scratch view", "─ scratch ─")
				waitGone(t, term, "the final card", "The scratch pane")
				return
			}
			waitText(t, term, "what comes after the last action", c.last)
			sendKeys(t, term, tuitest.Esc)
			waitGone(t, term, "the tour after esc", "Practice")
			waitGone(t, term, "what the tour needed", c.gone)
		})
	}
}

// TestTourCommandLeavesAgentsOut lists and starts tours from the shell. The
// tour of the agents page is on no list until an agent runs.
func TestTourCommandLeavesAgentsOut(t *testing.T) {
	base := t.TempDir()
	writeConfig(t, base, "[startup]\ndaemon = true\ntiled = true\n")
	if out := mustCLI(t, base, "tour"); !strings.Contains(out, "start ") || strings.Contains(out, "agents ") {
		t.Fatalf("the list with no session:\n%s", out)
	}
	term := startIn(t, base, startOpts{cols: 120, rows: 34, daemonDefault: true})
	waitBoot(t, term)
	newWindow(t, term)
	if out := mustCLI(t, base, "tour"); strings.Contains(out, "agents ") {
		t.Fatalf("the list with no agent:\n%s", out)
	}
	if out, err := tuiosCLI(t, base, "tour", "agents"); err == nil {
		t.Fatalf("the tour of the agents page started with no agent:\n%s", out)
	}
	if out, err := tuiosCLI(t, base, "tour", "nothing"); err == nil || !strings.Contains(out, "Run tuios tour for a list") {
		t.Fatalf("a wrong name: %v\n%s", err, out)
	}
	mustCLI(t, base, "set-agent-state", "working", "-w", "0", "--harness", "claude-code")
	waitUntil(t, "ASSERTION: the list has the tour of the agents page", uiTimeout, func() (bool, string) {
		out, _ := tuiosCLI(t, base, "tour")
		return strings.Contains(out, "agents "), out
	})
	mustCLI(t, base, "tour", "agents")
	waitText(t, term, "the tour of the agents page", "Your agents")
}

// TestTourOffersThePractice ends a tour with the tutor. The tutor gets every
// key at once, and the pane before it is as it was when the tutor ends.
func TestTourOffersThePractice(t *testing.T) {
	base := t.TempDir()
	writeConfig(t, base, "[startup]\ndaemon = true\ntiled = true\n")
	term := startIn(t, base, startOpts{cols: 120, rows: 34, daemonDefault: true})
	waitBoot(t, term)
	newWindow(t, term)
	sendKeys(t, term, tuitest.Ctrl('b'), "?")
	waitText(t, term, "the help", "t  tour")
	sendKeys(t, term, "t")
	for _, title := range []string{"This is a pane", "Split it", "Move between panes", "The dock", "The menu"} {
		waitText(t, term, "the step "+title, title)
		sendKeys(t, term, tuitest.Right)
	}
	waitText(t, term, "the last step", "Find the rest", "Practice")
	sendKeys(t, term, "p")
	waitText(t, term, "the first lesson of the tutor", "NEST", "The basics", "Open a window", "F2 menu")
	sendKeys(t, term, tuitest.Ctrl('b'), "q")
	waitText(t, term, "the menu of the tutor", "q leave")
	sendKeys(t, term, "q")
	waitGone(t, term, "the tutor and its keys", "NEST")
	waitText(t, term, "the one pane from before", "1:1")
	if s := term.Screen().Text(); strings.Contains(s, "tutor") {
		t.Fatalf("the tutor is still on the screen:\n%s", s)
	}
}

// TestTourStartsFromThePage starts the tour of a page from that page: with "?",
// and with a click on the words in the footer. The mouse then works the card,
// and Skip leaves the page open, because the person opened it.
func TestTourStartsFromThePage(t *testing.T) {
	base := t.TempDir()
	writeConfig(t, base, "[startup]\ndaemon = true\ntiled = true\n")
	repo := testutil.GitRepo(t)
	if err := os.WriteFile(filepath.Join(repo, "README"), []byte("two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	term := startIn(t, base, startOpts{cols: 120, rows: 34, daemonDefault: true, dir: repo})
	waitBoot(t, term)
	newWindow(t, term)

	sendKeys(t, term, tuitest.Ctrl('b'), "f")
	waitText(t, term, "the Files page", "sort name", "? tour")
	clickOnText(t, term, "? tour")
	waitText(t, term, "the tour of the Files page", "The Files page", "Skip")
	clickOnText(t, term, "Next")
	waitText(t, term, "the next step after a click", "Look at a file")
	clickOnText(t, term, "Back")
	waitText(t, term, "the step before after a click", "The Files page")
	clickOnText(t, term, "Skip")
	waitGone(t, term, "the tour after a click on Skip", "Skip")
	waitText(t, term, "the page the person opened", "sort name")
	sendKeys(t, term, "?")
	waitText(t, term, "the tour after the key", "The Files page", "Skip")
	sendKeys(t, term, tuitest.Esc)
	waitGone(t, term, "the tour after esc", "Skip")
	sendKeys(t, term, tuitest.Esc)
	waitGone(t, term, "the Files page after esc", "sort name")

	sendKeys(t, term, tuitest.Ctrl('b'), "v")
	waitText(t, term, "the review page", "esc close")
	sendKeys(t, term, "?")
	waitText(t, term, "the tour of the review page", "Skip", "Next")
	sendKeys(t, term, tuitest.Esc)
	waitGone(t, term, "the tour of the review page after esc", "Skip")
	waitText(t, term, "the review page the person opened", "esc close")
}

// TestTourWithTheMouse goes from the first start to the second pane with the
// mouse alone, on a small screen. The person clicks the offer, and the card
// names the button to click.
//
// How this could pass wrongly: the offer could be cut, and the click could
// open the message in full. The step after it must be the tour.
func TestTourWithTheMouse(t *testing.T) {
	base := t.TempDir()
	useShippedLooks(base)
	term := startIn(t, base, startOpts{cols: 80, rows: 24, shippedLooks: true})
	waitBoot(t, term)
	waitText(t, term, "the welcome question", welcomeQuestion)
	click := func(what, text string) {
		t.Helper()
		waitText(t, term, what, text)
		s := term.Screen()
		_, rows := s.Size()
		for y := rows - 1; y >= 0; y-- {
			if i := strings.LastIndex(s.Line(y), text); i >= 0 {
				mouseClick(t, term, len([]rune(s.Line(y)[:i]))+1, y, tuitest.MouseLeft, 0)
				return
			}
		}
	}
	click("the simple choice", "Simple controls")
	click("the start page", "new terminal")
	click("the offer in full", "New? Click for a tour.")
	waitText(t, term, "the first step", "This is a pane")
	click("the button of the card", "Next")
	waitText(t, term, "the split step with the button", "Split it", "Click Split or press")
	saveArtifact(t, term, artifactDir(t), "split")
	click("the button on the dock", "Split")
	waitText(t, term, "the step after the split", "Move between panes")
}

// TestTourIsOfferedOnTheFirstStart shows one line on a new install and none
// on the next start. It starts no tour. startup.tours = false hides the line.
func TestTourIsOfferedOnTheFirstStart(t *testing.T) {
	const line = "New to tuios?"
	base := t.TempDir()
	useShippedLooks(base)
	first := startIn(t, base, startOpts{cols: 120, rows: 34, shippedLooks: true})
	waitBoot(t, first)
	waitText(t, first, "the welcome question", welcomeQuestion)
	if strings.Contains(first.Screen().Text(), line) {
		t.Fatalf("the offer is there before the welcome question has an answer:\n%s", first.Snapshot())
	}
	sendKeys(t, first, tuitest.Esc)
	waitGone(t, first, "the welcome question", welcomeQuestion)
	newWindow(t, first)
	waitText(t, first, "the offer", line)
	saveArtifact(t, first, artifactDir(t), "offer")
	if strings.Contains(first.Screen().Text(), "Skip") {
		t.Fatalf("a tour started by itself:\n%s", first.Snapshot())
	}
	first.Close()

	second := startIn(t, base, startOpts{cols: 120, rows: 34, shippedLooks: true})
	waitBoot(t, second)
	newWindow(t, second)
	if err := second.WaitStable(uiTimeout); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(second.Screen().Text(), line) {
		t.Fatalf("the offer came a second time:\n%s", second.Snapshot())
	}
}
