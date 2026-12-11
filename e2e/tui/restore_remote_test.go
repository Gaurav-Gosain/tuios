package tuie2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
	"tuios.dev/shot"
)

// TestARestoredWindowWaitsForItsMachine: a window that ran on build comes back
// after a daemon restart while the link to build is down. It stays a window on
// build and says that it waits. When the link is up, a new shell opens on
// build in the folder the window had.
//
// Negative control: with the restore clearing the window's host, as it did
// before, the window comes back as a local shell and the wait for the
// "[waiting]" title fails.
func TestARestoredWindowWaitsForItsMachine(t *testing.T) {
	base := t.TempDir()
	remote := remoteMachine(t)
	gate := filepath.Join(base, "link-down")
	ssh := writeGatedFakeSSH(t, base, remote, gate)
	writeOneHostConfig(t, base, tuiosBin)
	env := []string{"TUIOS_SSH=" + ssh}
	far := filepath.Join(remote, "deploy-dir")
	if err := os.MkdirAll(far, 0o700); err != nil {
		t.Fatal(err)
	}
	if out, err := tuiosCLI(t, remote, "new", "far", "--detach"); err != nil {
		t.Fatalf("create the far session: %v\n%s", err, out)
	}
	if out, err := tuiosCLIEnv(t, base, env, "new", "home", "--detach"); err != nil {
		t.Fatalf("create the home session: %v\n%s", err, out)
	}
	waitForHostListing(t, base, func(s string) bool { return containsAll(s, "build", "up") }, "the daemon never reported build up")
	first, err := daemonWindows(base, "home")
	if err != nil || len(first.Windows) != 1 {
		t.Fatalf("list the new session's window: %v %+v", err, first)
	}
	if out, err := tuiosCLIEnv(t, base, env, "new-window", "deploy", "-s", "home", "--host", "build"); err != nil {
		t.Fatalf("create a window on build: %v\n%s", err, out)
	}
	if out, err := tuiosCLI(t, base, "close-window", "-s", "home", first.Windows[0].ID); err != nil {
		t.Fatalf("close the local window: %v\n%s", err, out)
	}
	if out, err := tuiosCLIEnv(t, base, env, "send-text", "-s", "home", "-w", "deploy", "cd "+far+"\n"); err != nil {
		t.Fatalf("cd in the far window: %v\n%s", err, out)
	}
	waitSavedRemoteWindow(t, base, "home", "build", far)

	if err := os.WriteFile(gate, nil, 0o600); err != nil {
		t.Fatalf("close the gate: %v", err)
	}
	if out, err := tuiosCLI(t, base, "kill-server"); err != nil {
		t.Fatalf("stop the daemon: %v\n%s", err, out)
	}

	term := startIn(t, base, startOpts{args: []string{"attach", "home"}, env: env})
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return containsAll(s.Text(), "[waiting] build", "This window ran on build")
	}, bootTimeout); err != nil {
		dumpLinkLogs(t, base, remote)
		t.Fatalf("ASSERTION: the restored window did not wait for build: %v\n%s", err, term.Snapshot())
	}
	restoreFrame(t, term, "restored-window-waits")

	openTheLink(t, gate)
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		text := s.Text()
		return contains(text, "This is a new shell on build") && !contains(text, "[waiting]")
	}, uiTimeout*6); err != nil {
		dumpLinkLogs(t, base, remote)
		t.Fatalf("ASSERTION: the window never opened on build when the link came up: %v\n%s", err, term.Snapshot())
	}
	if out, err := tuiosCLIEnv(t, base, env, "send-text", "-s", "home", "-w", "deploy", "echo AT-$(basename \"$PWD\")\n"); err != nil {
		t.Fatalf("type into the far window: %v\n%s", err, out)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return contains(s.Text(), "AT-deploy-dir")
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the new shell on build did not start in the window's folder: %v\n%s", err, term.Snapshot())
	}
	restoreFrame(t, term, "restored-window-on-build")
	wl, err := daemonWindows(base, "home")
	if err != nil {
		t.Fatalf("list the session's windows: %v", err)
	}
	if len(wl.Windows) != 1 {
		t.Fatalf("ASSERTION: the session has %d windows after the restore, want 1", len(wl.Windows))
	}
}

func restoreFrame(t *testing.T, term *tuitest.Terminal, name string) {
	t.Helper()
	saveFrame(t, term, name)
	if dir := os.Getenv("TUIOS_E2E_FRAMES"); dir != "" {
		savePNG(t, term.Screen(), shot.XTermPalette(), dir, name)
	}
}

func waitSavedRemoteWindow(t *testing.T, base, session, host, cwd string) {
	t.Helper()
	path := filepath.Join(xdgDir(base, "XDG_STATE_HOME"), "tuios", "sessions", session+".json")
	waitTextOf(t, "the saved state never held the window on "+host+" in its folder", uiTimeout, func() string {
		var state struct {
			Windows []struct {
				Host string `json:"host"`
				Cwd  string `json:"cwd"`
			} `json:"windows"`
		}
		if data, err := os.ReadFile(path); err == nil && json.Unmarshal(data, &state) == nil {
			for _, w := range state.Windows {
				if w.Host == host && w.Cwd == cwd {
					return "found"
				}
			}
		}
		return ""
	}, func(s string) bool { return s == "found" })
}
