package tuie2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestASwitchBackToAHostSessionDrawsItAtOnce: a session on a host that this
// client has shown before is drawn again the moment it is clicked, before
// the attach answers, and keys typed while the attach waits go to that
// session once it is live. The knob hold_host_attach holds the attach.
//
// Negative control: a client that draws a session only once its attach
// answers keeps the home session on screen for the whole hold, and the typed
// keys reach the home shell.
func TestASwitchBackToAHostSessionDrawsItAtOnce(t *testing.T) {
	base := t.TempDir()
	remote := remoteMachine(t)
	ssh := writeFakeSSHTo(t, base, remote)
	writeOneHostConfig(t, base, tuiosBin)
	hold := filepath.Join(base, "hold-attach")
	env := []string{"TUIOS_SSH=" + ssh, knob("hold_host_attach=" + hold)}

	if out, err := tuiosCLI(t, remote, "new", "far-shell", "--detach"); err != nil {
		t.Fatalf("create the far session: %v\n%s", err, out)
	}
	if out, err := tuiosCLI(t, remote, "send-text", "-s", "far-shell", "echo FAR-$((6*7))-READY\n"); err != nil {
		t.Fatalf("type into the far session: %v\n%s", err, out)
	}

	term := startIn(t, base, startOpts{args: []string{"new", "home"}, env: env})
	waitBoot(t, term)
	newWindow(t, term)
	enterTerminalMode(t, term)
	runInShell(t, term, "echo HOME-$((3*3))-READY", "HOME-9-READY", uiTimeout)
	toggleSidebarViaPalette(t, term)
	railShows(t, term, "far-shell")
	waitRailCurrent(t, term, "home")

	mouseClick(t, term, 3, railRowOf(term.Screen(), "far-shell"), tuitest.MouseLeft, 0)
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return railCurrentIs(s, "far-shell") && strings.Contains(s.Text(), "FAR-42-READY")
	}, bootTimeout); err != nil {
		t.Fatalf("the far session was never drawn: %v\n%s", err, term.Snapshot())
	}
	mouseClick(t, term, 3, railRowOf(term.Screen(), "home"), tuitest.MouseLeft, 0)
	waitRailCurrent(t, term, "home")
	if err := term.WaitForText("HOME-9-READY", uiTimeout); err != nil {
		t.Fatalf("the home session was never drawn again: %v\n%s", err, term.Snapshot())
	}

	if err := os.WriteFile(hold, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(hold) })
	clicked := time.Now()
	mouseClick(t, term, 3, railRowOf(term.Screen(), "far-shell"), tuitest.MouseLeft, 0)
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		text := s.Text()
		return strings.Contains(text, "FAR-42-READY") && !strings.Contains(text, "HOME-9-READY")
	}, time.Second); err != nil {
		t.Fatalf("ASSERTION: the far session was not drawn within 1s of the click while its attach was held: %v\n%s", err, term.Snapshot())
	}
	t.Logf("the far session was drawn %v after the click, before its attach answered", time.Since(clicked).Round(time.Millisecond))
	saveFrame(t, term, "switch-back-before-attach")

	if err := term.SendKeys("echo "); err != nil {
		t.Fatal(err)
	}
	if err := term.Paste("TYPED-"); err != nil {
		t.Fatal(err)
	}
	if err := term.SendKeys("$((7*6))-EARLY\r"); err != nil {
		t.Fatalf("type during the hold: %v", err)
	}
	stayTrue(t, "the typed keys wait while the attach is held", 300*time.Millisecond, func() (bool, string) {
		out, _ := tuiosCLI(t, remote, "capture-pane", "-s", "far-shell")
		return !strings.Contains(out, "TYPED-42-EARLY"), out
	})
	if out, _ := tuiosCLI(t, base, "capture-pane", "-s", "home"); strings.Contains(out, "TYPED-") {
		t.Fatalf("The paste reached the previous session during the switch.\n%s", out)
	}
	if err := os.Remove(hold); err != nil {
		t.Fatal(err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return railCurrentIs(s, "far-shell") && strings.Contains(s.Text(), "TYPED-42-EARLY")
	}, bootTimeout); err != nil {
		t.Fatalf("ASSERTION: the keys typed during the attach did not reach the far session: %v\n%s", err, term.Snapshot())
	}
	if out, _ := tuiosCLI(t, base, "capture-pane", "-s", "home"); strings.Contains(out, "TYPED-42") {
		t.Fatalf("ASSERTION: the keys typed during the attach reached the home session:\n%s", out)
	}
	if out, _ := tuiosCLI(t, remote, "capture-pane", "-s", "far-shell"); !strings.Contains(out, "TYPED-42-EARLY") {
		t.Fatalf("ASSERTION: the far shell did not run the typed command:\n%s", out)
	}
	alive(t, term, "after a switch back to a host session")
}
