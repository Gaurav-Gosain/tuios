package tuie2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

type sheetCard struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Project string `json:"project"`
	Holder  *struct {
		Window string `json:"window"`
	} `json:"holder"`
}

func sheetCards(t *testing.T, base string, env []string, sess string) []sheetCard {
	t.Helper()
	out, err := cliWithin(t, base, env, "task", "ls", "-s", sess, "--json")
	if err != nil {
		t.Fatalf("task ls -s %s: %v\n%s", sess, err, out)
	}
	var l struct {
		Tasks []sheetCard `json:"tasks"`
	}
	if err := json.Unmarshal([]byte(out), &l); err != nil {
		t.Fatalf("task ls -s %s --json: %v\n%s", sess, err, out)
	}
	return l.Tasks
}

func sheetTitles(cards []sheetCard) []string {
	titles := []string{}
	for _, c := range cards {
		titles = append(titles, c.Title)
	}
	return titles
}

// TestTheTaskSheetFilesOnTheAttachedHost files a card with the New task
// sheet (ctrl+b +) on a client attached to session far on alpha through a
// host link. This machine has a session far too. The card goes to far on
// alpha, with the project of the focused pane's folder on alpha, and the
// sheet offers no machine to start on. The client then moves to this
// machine's far from the rail, and a card filed there stays on this machine.
//
// How this could pass wrongly, written down first:
//   - The card could go to this machine's far, which has the same name. The
//     cards are read back with the CLI on each machine: alpha's far holds
//     the first card, and this machine's far and home hold none of it.
//   - The project could come from the client's own folder: the client runs
//     in a folder with no repository, so only alpha's pane can give the
//     sheet acme/api, and the card on alpha must carry it.
//   - The second half could pass because the sheet always files here: the
//     first half proves it does not.
//
// Negative control (NEGATIVE_CONTROLS.md): with taskCaptureFile on
// inboxCaller again, this machine's daemon refuses the first card, as the
// attach nonce is alpha's.
func TestTheTaskSheetFilesOnTheAttachedHost(t *testing.T) {
	f := startGlobalFleet(t)
	repo := filepath.Join(f.alpha, "api")
	lifeRepo(t, repo)
	gitIn(t, repo, "remote", "add", "origin", "git@example.com:acme/api.git")
	if out, err := cliWithin(t, f.alpha, f.env, "new-window", "-s", "far", "--cwd", repo, "api"); err != nil {
		t.Fatalf("new-window on alpha: %v\n%s", err, out)
	}
	if out, err := cliWithin(t, f.here, f.env, "new", "far", "--detach"); err != nil {
		t.Fatalf("start this machine's far: %v\n%s", err, out)
	}

	term := startIn(t, f.here, startOpts{args: []string{"attach", "--host", "alpha", "far"}, cols: 160, rows: 45,
		env: append([]string{"TERM=xterm-256color", "COLORTERM=truecolor", "TUIOS_KITTY_GRAPHICS=0"}, f.env...)})
	if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 2 }, bootTimeout); err != nil {
		t.Fatalf("the client never attached through alpha: %v\n%s", err, term.Snapshot())
	}
	dir := artifactDir(t)
	const sheet = "the first line is its title"
	windowManagementMode(t, term)
	sendKeys(t, term, tuitest.Ctrl('b'), "+")
	waitText(t, term, "the sheet on alpha", "New task", sheet)
	if err := term.WaitFor(func(s tuitest.Screen) bool { return strings.Contains(s.Text(), "acme/api") }, uiTimeout); err != nil {
		saveArtifact(t, term, dir, "attached-sheet")
		t.Fatalf("ASSERTION: the sheet on alpha never named the project of alpha's focused pane: %v\n%s", err, term.Snapshot())
	}
	_ = term.WaitStable(uiTimeout)
	saveArtifact(t, term, dir, "attached-sheet")
	if s := term.Screen().Text(); strings.Contains(s, "This machine") || strings.Contains(s, "Any machine") {
		t.Errorf("ASSERTION: the sheet on alpha offers this machine's linked machines\n%s", term.Snapshot())
	}
	sendKeys(t, term, "Card for far on alpha")
	waitText(t, term, "the title", "Card for far on alpha")
	sendKeys(t, term, tuitest.Enter)
	waitText(t, term, "the first card's toast", "Added t1")

	waitUntil(t, "the card filed on alpha never reached far on alpha", uiTimeout, func() (bool, string) {
		cards := sheetCards(t, f.alpha, f.env, "far")
		return len(cards) == 1, "alpha's far: " + toJSON(cards) + "\nthis machine's far: " + toJSON(sheetCards(t, f.here, f.env, "far")) + "\n" + term.Snapshot()
	})
	if c := sheetCards(t, f.alpha, f.env, "far")[0]; c.Title != "Card for far on alpha" || c.Project != "example.com/acme/api" {
		t.Errorf("ASSERTION: alpha's far holds %+v, want the card with project example.com/acme/api", c)
	}
	for _, sess := range []string{"far", "home"} {
		if got := sheetCards(t, f.here, f.env, sess); len(got) != 0 {
			t.Errorf("ASSERTION: the card filed on alpha is on this machine's %s too: %v", sess, sheetTitles(got))
		}
	}
	waitText(t, term, "the first card's toast", "Added t1 to acme/api.")

	toggleSidebarViaPalette(t, term)
	railShows(t, term, "local")
	clickRailSessionUnder(t, term, "local", "far")
	if err := term.WaitFor(func(s tuitest.Screen) bool { return railMarksUnder(s, "local", "far") }, uiTimeout); err != nil {
		t.Fatalf("the client never moved to this machine's far: %v\n%s", err, term.Snapshot())
	}
	windowManagementMode(t, term)
	sendKeys(t, term, tuitest.Ctrl('b'), "+")
	waitText(t, term, "the sheet on this machine", "New task", sheet, "This machine")
	_ = term.WaitStable(uiTimeout)
	saveArtifact(t, term, dir, "local-sheet")
	sendKeys(t, term, "Card for far here")
	waitText(t, term, "the second title", "Card for far here")
	sendKeys(t, term, tuitest.Enter)
	waitText(t, term, "the second card's toast", "Added t1")
	if got := sheetTitles(sheetCards(t, f.here, f.env, "far")); !slices.Equal(got, []string{"Card for far here"}) {
		t.Errorf("ASSERTION: this machine's far holds %q, want the card filed here", got)
	}
	if got := sheetTitles(sheetCards(t, f.alpha, f.env, "far")); !slices.Equal(got, []string{"Card for far on alpha"}) {
		t.Errorf("ASSERTION: alpha's far holds %q after the card filed here, want its own card alone", got)
	}
	alive(t, term, "after filing on alpha and here")
}

// TestTheTaskSheetStartsTheAgentOnTheAttachedHost files a card with
// ctrl+enter on a client attached to far on alpha. The fake claude is on
// the PATH of the daemons, not of the client. The sheet lists the agents
// installed on alpha, so it offers claude, and the agent starts in far on
// alpha, holding the card there.
//
// How this could pass wrongly, written down first:
//   - The sheet could list the client's own agents: the client's PATH has
//     no claude, so a sheet read on this machine says "none installed".
//   - The agent could start on this machine, which has no card: the holder
//     is read back on alpha and must be a window of far there.
func TestTheTaskSheetStartsTheAgentOnTheAttachedHost(t *testing.T) {
	requireReal(t, "the agent's program is found on the PATH of alpha's daemon, a process of its own")
	clientPath := agentFreePath(filepath.SplitList(os.Getenv("PATH"))...)
	fake := t.TempDir()
	mark, argv, prompt := filepath.Join(fake, "signed-in"), filepath.Join(fake, "argv"), filepath.Join(fake, "prompt")
	if err := os.WriteFile(mark, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	script := strings.NewReplacer("__MARK__", mark, "__ARGV__", argv, "__PROMPT__", prompt, "__TUIOS__", tuiosBin).Replace(fakeSheetClaude)
	if err := os.WriteFile(filepath.Join(fake, "claude"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fake+string(os.PathListSeparator)+clientPath)
	f := startGlobalFleet(t)

	term := startIn(t, f.here, startOpts{args: []string{"attach", "--host", "alpha", "far"}, cols: 160, rows: 45,
		env: append([]string{"PATH=" + clientPath, "TERM=xterm-256color", "COLORTERM=truecolor", "TUIOS_KITTY_GRAPHICS=0"}, f.env...)})
	if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 1 }, bootTimeout); err != nil {
		t.Fatalf("the client never attached through alpha: %v\n%s", err, term.Snapshot())
	}
	windowManagementMode(t, term)
	sendKeys(t, term, tuitest.Ctrl('b'), "+")
	waitText(t, term, "the sheet on alpha", "New task", "the first line is its title")
	if err := term.WaitFor(func(s tuitest.Screen) bool { return strings.Contains(s.Text(), "‹ claude ›") }, uiTimeout); err != nil {
		saveArtifact(t, term, artifactDir(t), "attached-sheet-agent")
		t.Fatalf("ASSERTION: the sheet on alpha never offered claude, which is installed on alpha: %v\n%s", err, term.Snapshot())
	}
	sendKeys(t, term, "Agent card on alpha")
	waitText(t, term, "the title", "Agent card on alpha")
	sendKeys(t, term, tuitest.Key("\x1b[13;5u"))
	waitTextFor(t, term, "the start toast", 60*time.Second, "claude works on it.")
	saveArtifact(t, term, artifactDir(t), "attached-started")

	holder := ""
	waitUntil(t, "the agent started from the sheet never held alpha's t1", 30*time.Second, func() (bool, string) {
		for _, c := range sheetCards(t, f.alpha, f.env, "far") {
			if c.ID == "t1" && c.Holder != nil {
				holder = c.Holder.Window
			}
		}
		return holder != "", term.Snapshot()
	})
	if _, ok := sessionWindowHosts(t, f.alpha, f.env, "far")[holder]; !ok {
		t.Fatalf("ASSERTION: t1 is held by %s, not a window of far on alpha", holder)
	}
	if got := sheetCards(t, f.here, f.env, "home"); len(got) != 0 {
		t.Errorf("ASSERTION: the card filed on alpha is on this machine's home too: %v", sheetTitles(got))
	}
	alive(t, term, "after starting an agent on alpha from the sheet")
}

// TestTheTaskSheetReadsAgainWhenTheClientMoves opens the New task sheet on
// a client attached to this machine's far, and moves the client to far on
// alpha with tuios switch-session while the sheet is open. The first enter
// after the move files no card: the sheet reads the project, the agents and
// the machines on alpha again, keeps the draft, and says the client moved.
// The second enter files the card on far on alpha, with the project of
// alpha's focused pane.
//
// How this could pass wrongly, written down first:
//   - The guard could hold back every card: the same client first files a
//     card on this machine without a move, and it is added at once.
//   - The notice could show while the card was filed anyway: no card is on
//     alpha after the first enter, and this machine's far holds only the
//     card filed before the move.
//   - The second card could carry the project read before the move: this
//     machine's far runs in a folder with no repository, so only alpha's
//     pane can give the card example.com/acme/api.
//
// Negative control (NEGATIVE_CONTROLS.md): without the guard in
// taskCaptureFile, the first enter after the move files the card on alpha
// with no project.
func TestTheTaskSheetReadsAgainWhenTheClientMoves(t *testing.T) {
	f := startGlobalFleet(t)
	repo := filepath.Join(f.alpha, "api")
	lifeRepo(t, repo)
	gitIn(t, repo, "remote", "add", "origin", "git@example.com:acme/api.git")
	if out, err := cliWithin(t, f.alpha, f.env, "new-window", "-s", "far", "--cwd", repo, "api"); err != nil {
		t.Fatalf("new-window on alpha: %v\n%s", err, out)
	}
	if out, err := cliWithin(t, f.here, f.env, "new", "far", "--detach", "--cwd", t.TempDir()); err != nil {
		t.Fatalf("start this machine's far: %v\n%s", err, out)
	}

	term := startIn(t, f.here, startOpts{args: []string{"attach", "far"}, cols: 160, rows: 45,
		env: append([]string{"TERM=xterm-256color", "COLORTERM=truecolor", "TUIOS_KITTY_GRAPHICS=0"}, f.env...)})
	if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 1 }, bootTimeout); err != nil {
		t.Fatalf("the client never attached to this machine's far: %v\n%s", err, term.Snapshot())
	}
	dir := artifactDir(t)
	const sheet = "the first line is its title"
	windowManagementMode(t, term)
	sendKeys(t, term, tuitest.Ctrl('b'), "+")
	waitText(t, term, "the sheet on this machine", "New task", sheet, "This machine")
	sendKeys(t, term, "Card before the move")
	waitText(t, term, "the first title", "Card before the move")
	sendKeys(t, term, tuitest.Enter)
	waitText(t, term, "the first card's toast", "Added t1 to far.")
	if got := sheetTitles(sheetCards(t, f.here, f.env, "far")); !slices.Equal(got, []string{"Card before the move"}) {
		t.Fatalf("ASSERTION: this machine's far holds %q, want the card filed without a move", got)
	}

	windowManagementMode(t, term)
	sendKeys(t, term, tuitest.Ctrl('b'), "+")
	waitText(t, term, "the second sheet on this machine", "New task", sheet, "This machine")
	sendKeys(t, term, "Card after the move")
	waitText(t, term, "the second title", "Card after the move")
	if out, err := cliWithin(t, f.here, f.env, "switch-session", "-s", "far", "alpha:far"); err != nil {
		t.Fatalf("move the client to far on alpha: %v\n%s", err, out)
	}
	sendKeys(t, term, tuitest.Enter)
	if err := term.WaitFor(func(s tuitest.Screen) bool { return strings.Contains(s.Text(), "Moved to far on alpha.") }, uiTimeout); err != nil {
		saveArtifact(t, term, dir, "moved-sheet")
		t.Fatalf("ASSERTION: the first enter after the move did not read the sheet's choices again: %v\nalpha's far: %s\n%s",
			err, toJSON(sheetCards(t, f.alpha, f.env, "far")), term.Snapshot())
	}
	if got := sheetCards(t, f.alpha, f.env, "far"); len(got) != 0 {
		t.Errorf("ASSERTION: the first enter after the move filed %v on alpha", sheetTitles(got))
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		text := s.Text()
		return strings.Contains(text, "acme/api") && strings.Contains(text, "Card after the move") && !strings.Contains(text, "This machine")
	}, uiTimeout); err != nil {
		saveArtifact(t, term, dir, "moved-sheet")
		t.Fatalf("ASSERTION: the sheet never showed alpha's project with the draft and no machine: %v\n%s", err, term.Snapshot())
	}
	_ = term.WaitStable(uiTimeout)
	saveArtifact(t, term, dir, "moved-sheet")
	sendKeys(t, term, tuitest.Enter)
	waitText(t, term, "the card's toast on alpha", "Added t1 to acme/api.")
	cards := sheetCards(t, f.alpha, f.env, "far")
	if len(cards) != 1 || cards[0].Title != "Card after the move" || cards[0].Project != "example.com/acme/api" {
		t.Errorf("ASSERTION: alpha's far holds %s, want the card after the move with project example.com/acme/api", toJSON(cards))
	}
	if got := sheetTitles(sheetCards(t, f.here, f.env, "far")); !slices.Equal(got, []string{"Card before the move"}) {
		t.Errorf("ASSERTION: this machine's far holds %q after the move, want the card filed before it alone", got)
	}
	alive(t, term, "after filing before and after a move")
}
