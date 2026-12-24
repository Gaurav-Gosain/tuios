package tuie2e

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/testknob"
	"github.com/Gaurav-Gosain/tuitest"
)

// TestRailDrawsAHostSessionBeforeItsHistoryLoads holds the far daemon on every
// request for a pane's history or images, the way a large state holds a slow
// link. A click on the far session must still draw its screen at once, with
// the text already on it, and the pane must then go live.
//
// A client that fetches each pane's full history before its first frame waits
// out the hold, so the rail keeps the old session current past the deadline.
func TestRailDrawsAHostSessionBeforeItsHistoryLoads(t *testing.T) {
	const hold = 4 * time.Second
	base := t.TempDir()
	remote := remoteMachine(t)
	ssh := writeFakeSSHTo(t, base, remote)
	writeOneHostConfig(t, base, tuiosBin)
	env := []string{"TUIOS_SSH=" + ssh}

	knobs := testknob.Env + "=" + testknob.Merge(os.Getenv(testknob.Env), "slow_pane_state_ms="+strconv.FormatInt(hold.Milliseconds(), 10))
	if out, err := tuiosCLIEnv(t, remote, []string{knobs}, "new", "far-shell", "--detach"); err != nil {
		t.Fatalf("create the far session: %v\n%s", err, out)
	}
	if out, err := tuiosCLI(t, remote, "send-text", "-s", "far-shell", "echo FAR-$((6*7))-READY\n"); err != nil {
		t.Fatalf("type into the far session: %v\n%s", err, out)
	}

	term := startIn(t, base, startOpts{args: []string{"new", "home"}, env: env})
	waitBoot(t, term)
	toggleSidebarViaPalette(t, term)
	railShows(t, term, "far-shell")
	waitRailCurrent(t, term, "home")

	clicked := time.Now()
	mouseClick(t, term, 3, railRowOf(term.Screen(), "far-shell"), tuitest.MouseLeft, 0)
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return railCurrentIs(s, "far-shell") && strings.Contains(s.Text(), "FAR-42-READY")
	}, hold/2); err != nil {
		t.Fatalf("ASSERTION: the far session was not drawn within %v of the click: %v\n%s", hold/2, err, term.Snapshot())
	}
	t.Logf("the far session was drawn %v after the click", time.Since(clicked).Round(time.Millisecond))
	saveFrame(t, term, "host-attach-before-history")

	runInShell(t, term, "echo LIVE-$((5*5))", "LIVE-25", hold+uiTimeout)
	alive(t, term, "after the history load")
}
