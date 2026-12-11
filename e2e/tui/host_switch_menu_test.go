package tuie2e

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
	"tuios.dev/shot"
)

func hostSwitchFrame(t *testing.T, term *tuitest.Terminal, name string) {
	t.Helper()
	saveFrame(t, term, name)
	if dir := os.Getenv("TUIOS_E2E_FRAMES"); dir != "" {
		savePNG(t, term.Screen(), shot.XTermPalette(), dir, name)
	}
}

func clickMenuRow(t *testing.T, term *tuitest.Terminal, label string) {
	t.Helper()
	row := screenRowOf(term.Screen(), label)
	if row < 0 {
		t.Fatalf("no menu row %q on screen\n%s", label, term.Snapshot())
	}
	col := strings.Index(term.Screen().Line(row), label)
	mouseClick(t, term, col, row, tuitest.MouseLeft, 0)
}

func openMachineMenu(t *testing.T, term *tuitest.Terminal, host string, want ...string) {
	t.Helper()
	row := railRowOf(term.Screen(), hostOpen+" "+host)
	if row < 0 {
		t.Fatalf("the rail has no row for %s\n%s", host, term.Snapshot())
	}
	mouseClick(t, term, 3, row, tuitest.MouseRight, 0)
	if err := term.WaitFor(func(s tuitest.Screen) bool { return containsAll(s.Text(), want...) }, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the menu of %s does not offer %q: %v\n%s", host, want, err, term.Snapshot())
	}
}

// TestAMachineMutesAndDisconnectsFromItsMenu: the rail menu of build mutes it
// in the Inbox and disconnects it. A muted build still sends its questions,
// and its errored agent stays out until it is unmuted. A disconnected build
// is not dialled and says so, until tuios hosts connect.
//
// Negative control: with the mute check cut from upsertHostLocked, the errored
// agent on build reaches the Inbox and the "rate limited" check fails.
func TestAMachineMutesAndDisconnectsFromItsMenu(t *testing.T) {
	base := t.TempDir()
	remote := remoteMachine(t)
	for _, s := range []string{"far", "asks"} {
		if out, err := tuiosCLI(t, remote, "new", s, "--detach"); err != nil {
			t.Fatalf("create the far session %s: %v\n%s", s, err, out)
		}
	}
	ssh := writeFakeSSHTo(t, base, remote)
	writeOneHostConfig(t, base, tuiosBin)
	env := []string{"TUIOS_SSH=" + ssh}

	term := startIn(t, base, startOpts{args: []string{"new", "home"}, env: env})
	waitBoot(t, term)
	waitForHostListing(t, base, func(s string) bool { return containsAll(s, "build", "up") }, "the daemon never reported build up")
	toggleSidebarViaPalette(t, term)
	if err := term.WaitFor(func(s tuitest.Screen) bool { return railRowOf(s, hostOpen+" build") >= 0 }, uiTimeout); err != nil {
		t.Fatalf("the rail never listed build: %v\n%s", err, term.Snapshot())
	}

	openMachineMenu(t, term, "build", "Mute in the Inbox", "Disconnect")
	hostSwitchFrame(t, term, "machine-menu")
	clickMenuRow(t, term, "Mute in the Inbox")
	waitForHostListing(t, base, func(s string) bool { return containsAll(s, "build", "muted") }, "tuios hosts never said build is muted")

	if out, err := tuiosCLI(t, remote, "set-agent-state", "-s", "far", "errored", "-m", "rate limited by the api"); err != nil {
		t.Fatalf("set-agent-state errored on build: %v\n%s", err, out)
	}
	if out, err := tuiosCLI(t, remote, "set-agent-state", "-s", "asks", "needs_input", "-m", "may I deploy now"); err != nil {
		t.Fatalf("set-agent-state needs_input on build: %v\n%s", err, out)
	}
	out := waitForAttention(t, base, env, "build:asks", "may I deploy now")
	if strings.Contains(out, "rate limited by the api") {
		t.Fatalf("ASSERTION: the errored agent of a muted machine reached the Inbox:\n%s", out)
	}
	if err := term.SendKeys(tuitest.Ctrl('b'), "i"); err != nil {
		t.Fatalf("open the Inbox: %v", err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		text := s.Text()
		return strings.Contains(text, "may I deploy now") && !strings.Contains(text, "rate limited")
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the Inbox of a muted machine is wrong: %v\n%s", err, term.Snapshot())
	}
	hostSwitchFrame(t, term, "muted-inbox")
	for range 4 {
		if !strings.Contains(term.Screen().Text(), "Search agents") {
			break
		}
		if err := term.SendKeys(promptKeyEsc); err != nil {
			t.Fatalf("close the Inbox: %v", err)
		}
		_ = term.WaitFor(func(s tuitest.Screen) bool { return !strings.Contains(s.Text(), "Search agents") }, time.Second)
	}

	if out, err := tuiosCLIEnv(t, base, env, "hosts", "unmute", "build"); err != nil {
		t.Fatalf("unmute build: %v\n%s", err, out)
	}
	waitForAttention(t, base, env, "build:far", "rate limited by the api")

	openMachineMenu(t, term, "build", "Disconnect")
	clickMenuRow(t, term, "Disconnect")
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		row := railRowOf(s, hostOpen+" build")
		return row >= 0 && strings.Contains(s.Line(row), "disconnected")
	}, uiTimeout*2); err != nil {
		t.Fatalf("ASSERTION: the rail never showed build as disconnected: %v\n%s", err, term.Snapshot())
	}
	hostSwitchFrame(t, term, "machine-disconnected")
	waitForHostListing(t, base, func(s string) bool { return containsAll(s, "build", "disconnected") }, "tuios hosts never said build is disconnected")

	if out, err := tuiosCLIEnv(t, base, env, "hosts", "connect", "build"); err != nil {
		t.Fatalf("connect build: %v\n%s", err, out)
	}
	waitForHostListing(t, base, func(s string) bool { return containsAll(s, "build", "up") && !strings.Contains(s, "disconnected") }, "build never came back up after tuios hosts connect")
	alive(t, term, "after the machine switches")
}
