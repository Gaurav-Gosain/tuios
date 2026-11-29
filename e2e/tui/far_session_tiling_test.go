package tuie2e

import (
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestInboxJumpTilesAnUnarrangedFarSession (#1599): with [startup] tiled on
// in this client's config, a session on build that build's daemon filled with
// no client attached comes up tiled when this client lands on it from the
// Inbox. Nobody had arranged it, so [startup] applies, as it does from the
// rail and from tuios attach --host. Before the fix the Inbox attached build
// and skipped [startup], so the two panes stayed in their floating cascade.
//
// NEGATIVE CONTROL in NEGATIVE_CONTROLS.md, "A far session the Inbox lands
// on takes [startup]".
func TestInboxJumpTilesAnUnarrangedFarSession(t *testing.T) {
	base := t.TempDir()
	remote := remoteMachine(t)
	ssh := writeFakeSSHTo(t, base, remote)
	writeOneHostConfig(t, base, tuiosBin)
	appendConfig(t, base, "\n[startup]\ntiled = true\n")
	env := []string{"TUIOS_SSH=" + ssh}

	for _, args := range [][]string{
		{"new", "far", "--detach"},
		{"new-window", "-s", "far", "one", "--no-focus"},
		{"set-window", "-s", "far", "-w", "0", "--name", "far-fix"},
		{"set-agent-state", "errored", "-s", "far", "-w", "far-fix", "--harness", "claude-code", "-m", "far-fix broke"},
	} {
		if out, err := tuiosCLI(t, remote, args...); err != nil {
			t.Fatalf("%v on build: %v\n%s", args, err, out)
		}
	}

	killDaemon(t, base)
	if out, err := tuiosCLIEnv(t, base, env, "new", "home", "--detach"); err != nil {
		t.Fatalf("create home: %v\n%s", err, out)
	}
	term := startIn(t, base, startOpts{cols: 140, rows: 44, args: []string{"attach", "home"}, env: env})
	waitWindowCount(t, term, 1, "home's pane")
	windowManagementMode(t, term)
	if err := term.SendKeys(tuitest.Ctrl('b'), "i"); err != nil {
		t.Fatalf("open the agents view: %v", err)
	}
	waitText(t, term, "build's Inbox item", "far-fix broke")
	_ = term.WaitStable(uiTimeout)
	if err := term.SendKeys(tuitest.Enter); err != nil {
		t.Fatalf("go to the far item: %v", err)
	}
	waitWindowCount(t, term, 2, "the far session's two panes")

	farPanesTiled(t, remote, "far", 2)
	saveFrame(t, term, "inbox-far-session-tiled")
	alive(t, term, "after the Inbox landed on an unarranged far session")
}

func farPanesTiled(t *testing.T, remote, session string, n int) {
	t.Helper()
	rects := waitForSettledGeometryIn(t, remote, session, n)
	info := sessionInfoOf(t, remote, session)
	area := 0
	for _, r := range rects {
		t.Logf("%s on build: pane %s (%d,%d) %dx%d", session, r.ID, r.X, r.Y, r.Width, r.Height)
		area += r.Width * r.Height
	}
	t.Logf("%s on build: %s, session %dx%d", session, info.TilingMode, info.Width, info.Height)
	if info.TilingMode != "tiling" {
		t.Fatalf("ASSERTION: %s on build is %q, want tiling from [startup] tiled", session, info.TilingMode)
	}
	for a := range rects {
		for b := a + 1; b < len(rects); b++ {
			if geomOverlap(rects[a], rects[b]) {
				t.Fatalf("ASSERTION: panes %s and %s of %s overlap: they float", rects[a].ID, rects[b].ID, session)
			}
		}
	}
	if area*2 < info.Width*info.Height {
		t.Fatalf("ASSERTION: the panes of %s cover %d of %dx%d cells: they float",
			session, area, info.Width, info.Height)
	}
}
