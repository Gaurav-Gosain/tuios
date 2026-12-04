package tuie2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestSSHWindowInAGlobalSessionRunsTheSSH (discussion #468): in a global
// session with a second machine up, "New window that runs the focused pane's
// ssh" asked which machine, like an ordinary new window, and the window on the
// picked machine was a plain shell. The pane's ssh decides the machine, so the
// action does not ask.
//
//  1. A pane here runs ssh. The palette row opens no machine picker, and the
//     new window is on this machine and runs the same ssh.
//  2. With appearance.new_window_follow_ssh on, prefix c in the global session
//     still asks which machine, as an ordinary new window does there.
//  3. A pane on alpha: the dock says that tuios cannot follow its ssh, and the
//     picker opens as for an ordinary new window.
//
// Frames "1-ssh-window", "2-prefix-c-asks" and "3-remote-pane" under
// TUIOS_E2E_FRAMES.
//
// NEGATIVE CONTROL (NEGATIVE_CONTROLS.md, "An ssh window in a global session
// runs the ssh"): with the picker back in newWindowFollowingSSH, step 1 fails
// on the picker. Without the NewWindowAsksForAMachine guard in the new_window
// handler, step 2 fails because prefix c opens a pane with no question.
// Without the remote pane notice, step 3 fails.
func TestSSHWindowInAGlobalSessionRunsTheSSH(t *testing.T) {
	requireReal(t, "OS process or perf topic")
	bin, runs := fakeSSH(t, t.TempDir())
	f := startGlobalFleetEnv(t, []string{"PATH=" + bin + ":" + os.Getenv("PATH")},
		map[string]string{"beta": "someone@betabox"})
	cfg := filepath.Join(f.here, "XDG_CONFIG_HOME", "tuios", "config.toml")
	data, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatalf("read this machine's config: %v", err)
	}
	const follow = "[appearance]\nnew_window_follow_ssh = true\n"
	withFollow := strings.Replace(string(data), "[appearance]\n", follow, 1)
	if withFollow == string(data) {
		withFollow += "\n" + follow
	}
	if err := os.WriteFile(cfg, []byte(withFollow), 0o600); err != nil {
		t.Fatalf("write this machine's config: %v", err)
	}
	for _, args := range [][]string{
		{"new", "global", "--global"},
		{"new-window", "local", "-s", "global"},
		{"new-window", "far", "-s", "global", "--host", "alpha"},
	} {
		if out, err := tuiosCLIEnv(t, f.here, f.env, args...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	term := startIn(t, f.here, startOpts{args: []string{"attach", "global"}, env: f.env})
	if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 2 }, bootTimeout); err != nil {
		t.Fatalf("the client never showed the 2 windows of the global session: %v\n%s", err, term.Snapshot())
	}

	var local, far string
	for id, host := range sessionWindowHosts(t, f.here, f.env, "global") {
		switch host {
		case "":
			local = id
		case "alpha":
			far = id
		}
	}
	if local == "" || far == "" {
		t.Fatalf("setup: want a pane here and a pane on alpha, got %v", sessionWindowHosts(t, f.here, f.env, "global"))
	}
	if out, err := cliWithin(t, f.here, f.env, "send-text", "-s", "global", "-w", local, "ssh -p 2222 pollen@fakehost\n"); err != nil {
		t.Fatalf("type ssh into the local pane: %v: %s", err, out)
	}
	waitUntil(t, "the local pane never ran the fake ssh", shellTimeout, func() (bool, string) {
		out, _ := cliWithin(t, f.here, f.env, "capture-pane", "-s", "global", "-w", local)
		return strings.Contains(out, "FAKESSH-RUN-0-UP"), out
	})
	focusGlobalPane(t, f, local)

	before := sessionWindowHosts(t, f.here, f.env, "global")
	openPaletteRow(t, term, "window that runs", "New window that runs the focused pane's ssh")
	if term.WaitFor(func(s tuitest.Screen) bool { return pickerOpen(s, pickerWindowTitle) }, 2*time.Second) == nil {
		saveFrame(t, term, "1-ssh-window")
		t.Fatalf("ASSERTION: the ssh window asked which machine to run on\n%s", term.Snapshot())
	}
	id, host, ok := waitNewWindow(t, f.here, f.env, "global", before, 20*time.Second)
	if !ok {
		t.Fatalf("ASSERTION: no window appeared after the ssh window row\n%s", term.Snapshot())
	}
	if host != "" {
		t.Fatalf("ASSERTION: the ssh window %s is on %q, want this machine", id, host)
	}
	wantArgs(t, term, "the ssh window", sshRunArgs(t, term, runs, 1),
		[]string{"-p", "2222", "-o", "ControlMaster=no", "pollen@fakehost"})
	saveFrame(t, term, "1-ssh-window")

	focusGlobalPane(t, f, local)
	sendKeys(t, term, tuitest.Ctrl('b'), "c")
	if err := term.WaitFor(func(s tuitest.Screen) bool { return pickerOpen(s, pickerWindowTitle) }, uiTimeout); err != nil {
		saveFrame(t, term, "2-prefix-c-asks")
		t.Fatalf("ASSERTION: with new_window_follow_ssh on, prefix c in the global session did not ask which machine: %v\n%s", err, term.Snapshot())
	}
	saveFrame(t, term, "2-prefix-c-asks")
	sendKeys(t, term, tuitest.Esc)
	waitPickerClosed(t, term, pickerWindowTitle)

	focusGlobalPane(t, f, far)
	openPaletteRow(t, term, "window that runs", "New window that runs the focused pane's ssh")
	if err := term.WaitForText("tuios cannot follow ssh on alpha.", uiTimeout); err != nil {
		saveFrame(t, term, "3-remote-pane")
		t.Fatalf("ASSERTION: the dock does not say that the ssh of a pane on alpha cannot be followed: %v\n%s", err, term.Snapshot())
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool { return pickerOpen(s, pickerWindowTitle) }, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the ssh window of a pane on alpha did not ask which machine: %v\n%s", err, term.Snapshot())
	}
	saveFrame(t, term, "3-remote-pane")
	sendKeys(t, term, tuitest.Esc)
	waitPickerClosed(t, term, pickerWindowTitle)
}

func focusGlobalPane(t *testing.T, f *globalFleet, id string) {
	t.Helper()
	if out, err := cliWithin(t, f.here, f.env, "focus-window", "--session", "global", id); err != nil {
		t.Fatalf("focus %s: %v: %s", id, err, out)
	}
	waitUntil(t, "focus never reached "+id, uiTimeout, func() (bool, string) {
		out, _ := cliWithin(t, f.here, f.env, "list-windows", "-s", "global", "--json")
		var v struct {
			Windows []struct {
				ID      string `json:"window_id"`
				Focused bool   `json:"focused"`
			} `json:"windows"`
		}
		if json.Unmarshal([]byte(out), &v) != nil {
			return false, out
		}
		for _, w := range v.Windows {
			if w.Focused {
				return w.ID == id, out
			}
		}
		return false, out
	})
}
