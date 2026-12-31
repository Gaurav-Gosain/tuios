package tuie2e

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestPicturesAndRepliesSurviveAnUpgrade attaches a client, sends an agent a
// reply, draws a picture in a pane and upgrades the daemon to a copy of the
// same build. The client that follows the upgrade draws the picture where it
// was, and so does a client attached afterwards. That client also has the sent
// reply in the history of the reply area.
//
// How it could pass wrongly:
//   - The first client could keep the picture and the reply by itself. The
//     second client is a new process, so it has only what the daemon gives it.
//   - The queued reply shows in the thread too. The history is checked in the
//     reply area, on the line of the draft.
func TestPicturesAndRepliesSurviveAnUpgrade(t *testing.T) {
	requireReal(t, "live upgrade execs a new binary")
	const reply = "Use the grid gap instead."
	base, _ := echoThreadBase(t, "")
	second := copyTuios(t)
	attach := func() (*tuitest.Terminal, *kittyHost) {
		host := newKittyHost()
		term := attachIn(t, base, "home", startOpts{cols: 140, rows: 44, shippedLooks: true, out: host,
			env: []string{"TERM=xterm-256color", "COLORTERM=truecolor", "TUIOS_SIXEL_GRAPHICS=0"}})
		host.answerProbe(t, term)
		clientShows(t, base, "home")
		return term, host
	}
	agents := func(term *tuitest.Terminal) {
		if err := term.SendKeys(tuitest.Ctrl('b'), "i"); err != nil {
			t.Fatal(err)
		}
		waitText(t, term, "the thread", "Fix the header padding.", "Looking at the header now.")
		_ = term.WaitStable(uiTimeout)
	}
	placedAgain := func(host *kittyHost, mark, want string) {
		waitUntil(t, "the picture is where it was, "+mark, uiTimeout, func() (bool, string) {
			got := sinceMark(host.bytes(), mark)
			return lastPlacedAt(got) == want, "want " + want + "\n" + graphicsReport(got)
		})
	}

	term, host := attach()
	agents(term)
	sendReply(t, term, reply)
	waitText(t, term, "the queued reply", reply, "Waits until the agent stops work")
	if err := term.SendKeys(tuitest.Esc); err != nil {
		t.Fatal(err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool { return !strings.Contains(s.Text(), reply) }, uiTimeout); err != nil {
		t.Fatalf("the agents view did not close: %v\n%s", err, term.Snapshot())
	}
	windowManagementMode(t, term)
	enterTerminalMode(t, term)
	host.mark("shown")
	runToExit(t, term, "clear; cat "+writeSwitchImage(t)+"; echo; echo AFT''ER")
	shownAt := ""
	waitUntil(t, "the host places the picture", uiTimeout, func() (bool, string) {
		shown := sinceMark(host.bytes(), "shown")
		shownAt = lastPlacedAt(shown)
		return shownAt != "", graphicsReport(shown)
	})

	host.mark("followed")
	upgradeTo(t, base, second)
	waitText(t, term, "the client follows the upgrade", "The daemon was upgraded. tuios reattached.", "AFTER")
	placedAgain(host, "followed", shownAt)
	_ = term.Close()
	waitNoClientOn(t, base, "home")

	term, host = attach()
	waitText(t, term, "the pane after the upgrade", "AFTER")
	placedAgain(host, "attached", shownAt)
	agents(term)
	if err := term.SendKeys("r"); err != nil {
		t.Fatal(err)
	}
	_ = term.WaitStable(uiTimeout)
	if err := term.SendKeys(tuitest.Up); err != nil {
		t.Fatal(err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool { return strings.Contains(s.Text(), "› "+reply) }, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the reply area has no history after the upgrade: %v\n%s", err, term.Snapshot())
	}
	saveCockpitFrames(t, term, "reply-history-after-upgrade")
}
