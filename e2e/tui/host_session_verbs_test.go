package tuie2e

import (
	"strings"
	"testing"
)

func squeeze(s string) string { return strings.Join(strings.Fields(s), "") }

// TestSessionVerbsReachTheHostInTheSessionFlag: set-window, list-workspaces,
// select-workspace, set-layout and move-window with -s HOST:SESSION act on the
// session on HOST, as send-text does. A verb that works only on this machine,
// such as new-window, refuses the host and names it.
//
// How it could pass wrongly: home's daemon answering the verb itself would
// look for a session named build:far and fail, so the rename and the move are
// read on build, through build's CLI.
//
// Negative control: with runSetWindow calling localVerb again, set-window
// fails with "session build:far not found".
func TestSessionVerbsReachTheHostInTheSessionFlag(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	remote := remoteMachine(t)
	startLinkedPair(t, base, remote, "far")
	mustCLI(t, remote, "new-window", "-s", "far", "probe", "--no-focus")

	out := mustCLI(t, base, "set-window", "-s", "build:far", "-w", "probe", "--name", "renamed")
	if !strings.Contains(out, "on build") {
		t.Errorf("ASSERTION: set-window does not say it acted on build: %s", out)
	}
	if got := mustCLI(t, remote, "list-windows", "-s", "far"); !strings.Contains(got, "renamed") {
		t.Fatalf("ASSERTION: the pane on build was not renamed:\n%s", got)
	}

	if got := mustCLI(t, base, "list-workspaces", "-s", "build:far", "--json"); !strings.Contains(squeeze(got), `"untrusted":true`) {
		t.Errorf("ASSERTION: list-workspaces from build is not marked untrusted: %s", got)
	}
	mustCLI(t, base, "move-window", "-s", "build:far", "-w", "renamed", "3")
	mustCLI(t, base, "select-workspace", "-s", "build:far", "3")
	// set-layout needs a client attached to far on build. Either answer
	// must come from build, never "session build:far not found" from home.
	if out, err := tuiosCLIEnv(t, base, nil, "set-layout", "-s", "build:far", "--equalize"); err != nil && !strings.HasPrefix(strings.TrimSpace(out), "On build") {
		t.Errorf("ASSERTION: set-layout -s build:far was not answered by build: %v\n%s", err, out)
	}
	if got := mustCLI(t, remote, "list-workspaces", "-s", "far", "--json"); !strings.Contains(squeeze(got), `"current_workspace":3`) {
		t.Errorf("ASSERTION: build's session far does not show workspace 3 after select-workspace:\n%s", got)
	}

	out, err := tuiosCLIEnv(t, base, nil, "new-window", "-s", "build:far", "--no-focus")
	if err == nil || !strings.Contains(out, "not supported yet") || !strings.Contains(out, "build") {
		t.Errorf("ASSERTION: new-window -s build:far did not refuse the host: err=%v\n%s", err, out)
	}
}
