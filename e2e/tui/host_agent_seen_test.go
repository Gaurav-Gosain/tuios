package tuie2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

func waitRailSessionMark(t *testing.T, term *tuitest.Terminal, session, mark, what string) {
	t.Helper()
	other := "■"
	if mark == "■" {
		other = "○"
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		r := railRowOf(s, session)
		if r < 0 {
			return false
		}
		line := railLine(s, r)
		return strings.Contains(line, mark) && !strings.Contains(line, other)
	}, uiTimeout); err != nil {
		t.Fatalf("the rail row for %q never showed %s (%s): %v\n%s",
			session, mark, what, err, term.Snapshot())
	}
}

func finishFocusedAgentIn(t *testing.T, base, session string) string {
	t.Helper()
	wl, err := daemonWindows(base, session)
	if err != nil || len(wl.Windows) == 0 {
		t.Fatalf("list-windows %s: err=%v windows=%d", session, err, len(wl.Windows))
	}
	id := wl.FocusedWindowID
	if id == "" {
		id = wl.Windows[0].ID
	}
	for _, state := range []string{"working", "done"} {
		if out, err := tuiosCLI(t, base, "set-agent-state", "-s", session, "-w", id, state, "--harness", "claude-code"); err != nil {
			t.Fatalf("set-agent-state %s %s: %v\n%s", session, state, err, out)
		}
	}
	return id
}

// TestCrossHostDonePaneStaysSeenAcrossSwitchAndReattach is #3221: a finished
// agent pane on another machine reads unread (■) in the sessions rail until
// this client switches to it, then stays seen (○) across host switches in both
// directions and across a client detach/re-attach (including after a local
// session change triggers window-keyed pruning), and returns to unread (■)
// when the remote pane finishes a newer turn.
//
// How it could pass wrongly, written down first:
//   - No mark at all would pass a check that only rejects ■. Every step checks
//     for the exact glyph (■ before seeing and on a new turn, ○ after seeing).
//   - Seeing could come from a focus move rather than the host switch itself.
//     far-done has one pane and nothing focuses it after the switch.
//   - Re-attach could keep the seen bit only because pruning had not run yet.
//     After re-attach, creating a new local session fires SessionsChangedMsg
//     and pruneWindowKeyedState before checking far-done still shows ○.
//
// Negative controls in NEGATIVE_CONTROLS.md, "Cross-host finished agent seen state".
func TestCrossHostDonePaneStaysSeenAcrossSwitchAndReattach(t *testing.T) {
	base := t.TempDir()
	remote := remoteMachine(t)
	ssh := writeFakeSSHTo(t, base, remote)
	writeOneHostConfig(t, base, tuiosBin)
	cfg := filepath.Join(base, "XDG_CONFIG_HOME", "tuios", "config.toml")
	body, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	body = append(body, "\n[appearance.sidebar]\nenabled = true\nposition = \"left\"\nwidth = 24\n"...)
	if err := os.WriteFile(cfg, body, 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	env := []string{"TUIOS_SSH=" + ssh}

	if out, err := tuiosCLIEnv(t, base, env, "new", "home", "--detach"); err != nil {
		t.Fatalf("create home: %v\n%s", err, out)
	}
	if out, err := tuiosCLIEnv(t, base, env, "new", "local-done", "--detach"); err != nil {
		t.Fatalf("create local-done: %v\n%s", err, out)
	}
	finishFocusedAgentIn(t, base, "local-done")

	mustCLI(t, remote, "new", "far-done", "--detach")
	farWin := finishFocusedAgentIn(t, remote, "far-done")

	term := startIn(t, base, startOpts{args: []string{"attach", "home"}, env: env})
	for _, want := range []string{hostOpen + " local", "home", "local-done", hostOpen + " build", "far-done"} {
		railShows(t, term, want)
	}
	waitRailCurrent(t, term, "home")

	waitRailSessionMark(t, term, "local-done", "■", "unread local session before viewing")
	waitRailSessionMark(t, term, "far-done", "■", "unread remote session before viewing")

	mouseClick(t, term, 3, railRowOf(term.Screen(), "local-done"), tuitest.MouseLeft, 0)
	waitRailCurrent(t, term, "local-done")
	mouseClick(t, term, 3, railRowOf(term.Screen(), "home"), tuitest.MouseLeft, 0)
	waitRailCurrent(t, term, "home")
	waitRailSessionMark(t, term, "local-done", "○", "seen local session")

	mouseClick(t, term, 3, railRowOf(term.Screen(), "far-done"), tuitest.MouseLeft, 0)
	waitRailCurrent(t, term, "far-done")
	waitRailSessionMark(t, term, "local-done", "○", "seen local session viewed from remote host")
	waitRailSessionMark(t, term, "far-done", "○", "focused single-pane remote session marked seen on switch")

	mouseClick(t, term, 3, railRowOf(term.Screen(), "home"), tuitest.MouseLeft, 0)
	waitRailCurrent(t, term, "home")
	waitRailSessionMark(t, term, "far-done", "○", "seen remote session after switching back to local")
	saveFrame(t, term, "cross-host-seen-after-switch")

	if err := term.SendKeys(tuitest.Ctrl('b'), "d"); err != nil {
		t.Fatalf("send leader d: %v", err)
	}
	waitExit(t, term, "after leader d")

	second := startIn(t, base, startOpts{args: []string{"attach", "home"}, env: env})
	for _, want := range []string{hostOpen + " local", "home", "local-done", hostOpen + " build", "far-done"} {
		railShows(t, second, want)
	}
	waitRailCurrent(t, second, "home")
	waitRailSessionMark(t, second, "far-done", "○", "seen remote session after detach and re-attach")

	if out, err := tuiosCLIEnv(t, base, env, "new", "poke", "--detach"); err != nil {
		t.Fatalf("create poke: %v\n%s", err, out)
	}
	railShows(t, second, "poke")
	waitRailSessionMark(t, second, "far-done", "○", "seen remote session after post-reattach prune")
	saveFrame(t, second, "cross-host-seen-after-reattach")

	for _, state := range []string{"working", "done"} {
		if out, err := tuiosCLI(t, remote, "set-agent-state", "-s", "far-done", "-w", farWin, state, "--harness", "claude-code"); err != nil {
			t.Fatalf("set-agent-state second turn %s: %v\n%s", state, err, out)
		}
	}
	waitRailSessionMark(t, second, "far-done", "■", "remote session unread again after new finished turn")
	saveFrame(t, second, "cross-host-unread-on-new-turn")
	alive(t, second, "after cross-host seen and new turn checks")
}
