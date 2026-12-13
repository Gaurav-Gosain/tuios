package tuie2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestDisplayFollowsTheClientBackFromAHost is the person's case after a
// reboot: a daemon with no display, a desktop client with a Wayland socket
// and an X11 display, and a trip to a session on a linked host and back.
// The client builds a new connection for each switch. The connection back
// to this machine must carry the client's display again, or the session's
// Wayland link stays removed and new panes get no DISPLAY. A burst of tuios
// commands run inside a pane must not move the link either.
//
// Negative controls: see NEGATIVE_CONTROLS.md, "The display follow".
func TestDisplayFollowsTheClientBackFromAHost(t *testing.T) {
	noDisplay(t)
	t.Setenv("SSH_AUTH_SOCK", "")
	base := t.TempDir()
	remote := remoteMachine(t)
	ssh := writeFakeSSHTo(t, base, remote)
	t.Setenv("TUIOS_SSH", ssh)
	writeOneHostConfig(t, base, tuiosBin)
	probe := displayProbe(t, base)
	if out, err := tuiosCLI(t, remote, "new", "far", "--detach"); err != nil {
		t.Fatalf("create the far session: %v\n%s", err, out)
	}
	const sess = "home"
	if out, err := tuiosCLI(t, base, "new", sess, "--detach"); err != nil {
		t.Fatalf("create session: %v: %s", err, out)
	}
	link := readDisplayEnv(t, base, sess).Link
	sock := fakeWayland(t, xdgDir(base, "XDG_RUNTIME_DIR"), "wayland-rt", "TOKEN-RT")
	x11 := fakeX11(t, "TOKEN-XRT")
	term := displayClient(t, base, sess, "WAYLAND_DISPLAY=wayland-rt", "DISPLAY="+x11, "TUIOS_SSH="+ssh)
	waitLinkTo(t, link, sock, "after the desktop client attached")

	toggleSidebarViaPalette(t, term)
	for _, want := range []string{hostOpen + " local", sess, hostOpen + " build", "far"} {
		railShows(t, term, want)
	}
	clickRailSessionUnder(t, term, "build", "far")
	if err := term.WaitFor(func(s tuitest.Screen) bool { return railMarksUnder(s, "build", "far") }, uiTimeout); err != nil {
		t.Fatalf("the rail never marked far under build: %v\n%s", err, term.Snapshot())
	}
	waitLinkTo(t, link, "", "after the client left for the host")

	clickRailSessionUnder(t, term, "local", sess)
	if err := term.WaitFor(func(s tuitest.Screen) bool { return railMarksUnder(s, "local", sess) }, uiTimeout); err != nil {
		t.Fatalf("the rail never marked home under local: %v\n%s", err, term.Snapshot())
	}
	waitLinkTo(t, link, sock, "after the client came back from the host")

	burst := fmt.Sprintf("clear; for i in 1 2 3 4 5 6 7 8 9 10; do %s ls >/dev/null 2>&1; done; echo BURST-$((6*7))\n", tuiosBin)
	if out, err := tuiosCLI(t, base, "send-text", "-s", sess, burst); err != nil {
		t.Fatalf("send-text: %v\n%s", err, out)
	}
	if err := term.WaitForText("BURST-42", uiTimeout); err != nil {
		t.Fatalf("the burst of tuios commands never finished: %v\n%s", err, term.Snapshot())
	}
	waitLinkTo(t, link, sock, "after a burst of tuios commands inside a pane")

	if out, err := tuiosCLI(t, base, "new-window", "-s", sess, "back"); err != nil {
		t.Fatalf("new-window: %v\n%s", err, out)
	}
	got := runProbe(t, base, sess, "back", probe)
	if got["WL"] != link || got["WL_GOT"] != "TOKEN-RT" {
		t.Fatalf("a new pane did not reach the desktop's Wayland socket through %s: %v", link, got)
	}
	if got["X"] != x11 || got["X_GOT"] != "TOKEN-XRT" {
		t.Fatalf("a new pane did not get the desktop's X11 display %s: %v", x11, got)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool { return strings.Contains(s.Text(), "PROBE WL_GOT=TOKEN-RT") }, uiTimeout); err != nil {
		t.Fatalf("the probe's summary never showed: %v\n%s", err, term.Snapshot())
	}
	saveArtifact(t, term, artifactDir(t), "display-host-round-trip")
}
