package tuie2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

// A link that drops under an attached session, on screen.
//
// The report this file exists for, in the maintainer's words: "the ssh
// connection is not very reliable btw, i connected to oci and it keeps dropping
// and it very rudely just switches off from the terminal i was working on".
// Two failures. The link dropped, and the client answered by closing every pane
// and putting him back on his own machine.
//
// The second is what these tests hold. The daemon on the host owns the session
// and is still running it, so a dropped pipe is this client's problem to solve,
// not the person's. What must happen: the pane stays on screen, the dock says
// the link is being dialed again, and the session comes back with its content
// and with the place in the history the person was reading.
//
// Everything here goes through the real transport. The ssh stand-in drops
// ssh's options and runs the command locally with the far machine's XDG
// directories, so `ssh build tuios stdio-proxy` reaches a second real daemon
// over a real pipe. No network is used and nothing reads the developer's ssh
// configuration.
//
// NEGATIVE CONTROLS are recorded in NEGATIVE_CONTROLS.md and in the report for
// this change. Each was run by mutating the shipped code and watching a named
// assertion fail.

func waitLinkBack(term *tuitest.Terminal, within time.Duration) error {
	_ = term.WaitForText("Reconnecting to build", uiTimeout)
	return term.WaitFor(func(s tuitest.Screen) bool {
		return !strings.Contains(s.Text(), "Reconnecting to build")
	}, within)
}

func attachOnBuild(t *testing.T, base string, env []string, farSession string) *tuitest.Terminal {
	t.Helper()
	term := startIn(t, base, startOpts{args: []string{"new", "home"}, env: env})
	waitBoot(t, term)
	toggleSidebarViaPalette(t, term)
	railShows(t, term, farSession)
	clickRailSession(t, term, farSession)
	waitRailCurrent(t, term, farSession)
	return term
}

func clickRailSession(t *testing.T, term *tuitest.Terminal, session string) {
	t.Helper()
	s := term.Screen()
	_, rows := s.Size()
	row := -1
	for r := range rows {
		if c := strings.Index(s.Line(r), session); c >= 0 && c < sidebarBand {
			row = r
			break
		}
	}
	if row < 0 {
		t.Fatalf("no remote session row for %s:\n%s", session, term.Snapshot())
	}
	mouseClick(t, term, 3, row, tuitest.MouseLeft, 0)
}

func freezeTheLink(t *testing.T) {
	t.Helper()
	pids := testProxies(t)
	if len(pids) == 0 {
		t.Fatalf("find the link's proxy: no stdio-proxy serves a machine this test made")
	}
	for _, pid := range pids {
		if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
			t.Fatalf("stop the link's proxy %d: %v", pid, err)
		}
	}
	t.Cleanup(func() {
		for _, pid := range pids {
			_ = syscall.Kill(pid, syscall.SIGCONT)
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	})
}

func breakTheLink(t *testing.T) {
	t.Helper()
	pids := testProxies(t)
	if len(pids) == 0 {
		t.Fatalf("kill the link's proxy: no stdio-proxy serves a machine this test made")
	}
	for _, pid := range pids {
		_ = syscall.Kill(pid, syscall.SIGTERM)
	}
}

// TestAHostSessionStaysAttached is the drop itself, and it is the first thing
// to fix because it needed no network to happen.
//
// The daemon answered open-host-connection under a ten second write deadline
// and then handed the connection to the relay, which cleared the read deadline
// and left the write one armed. Eleven seconds into every attached session the
// far pane printed something, that write failed with "i/o timeout", and the
// client was told it had lost the link. Nothing else had to go wrong.
//
// The wait is longer than that window on purpose. A session that survives
// twenty-five seconds of a pane printing has passed the deadline twice over.
func TestAHostSessionStaysAttached(t *testing.T) {
	requireReal(t, "real ssh or sshd")
	base := t.TempDir()
	remote := remoteMachine(t)
	ssh := writeFakeSSHTo(t, base, remote)
	writeOneHostConfig(t, base, tuiosBin)
	env := []string{"TUIOS_SSH=" + ssh}

	if out, err := tuiosCLI(t, remote, "new", "far-steady", "--detach"); err != nil {
		t.Fatalf("create the far session: %v\n%s", err, out)
	}
	term := attachOnBuild(t, base, env, "far-steady")
	toggleSidebarViaPalette(t, term)

	runInShell(t, term, "{ for i in $(seq 1 40); do echo TICK-$i; sleep 1; done; } & echo TICK\"\"ER-UP", "TICKER-UP", shellTimeout)
	if err := term.WaitForText("TICK-3", shellTimeout); err != nil {
		t.Fatalf("the far pane never printed: %v\n%s", err, term.Snapshot())
	}

	deadline := time.Now().Add(25 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(term.Screen().Text(), "Reconnecting to build") {
			t.Fatalf("ASSERTION: the session on build dropped on its own, with no network between the two machines. %v after the attach.\n%s",
				25*time.Second-time.Until(deadline), term.Snapshot())
		}
		time.Sleep(500 * time.Millisecond)
	}
	if out, _ := tuiosCLI(t, base, "hosts"); strings.Contains(out, "the link dropped") {
		t.Fatalf("ASSERTION: the link dropped while nothing was wrong with it:\n%s", out)
	}
	t.Logf("a session on build, still attached after 25 seconds:\n%s", term.Snapshot())
	alive(t, term, "after a long attached session on a host")
}

// TestALinkThatDropsIsDialedAgainAndThePaneComesBack is the whole fix in one
// frame.
//
// The pane is left where it is while the link is dialed again, the dock says so
// in one line, and when the link is back the pane is live: a command typed
// after the reconnect runs on the far machine and its output is drawn here.
func TestALinkThatDropsIsDialedAgainAndThePaneComesBack(t *testing.T) {
	requireReal(t, "real ssh or sshd")
	base := t.TempDir()
	remote := remoteMachine(t)
	ssh := writeFakeSSHTo(t, base, remote)
	writeOneHostConfig(t, base, tuiosBin)
	env := []string{"TUIOS_SSH=" + ssh}

	if out, err := tuiosCLI(t, remote, "new", "far-shell", "--detach"); err != nil {
		t.Fatalf("create the far session: %v\n%s", err, out)
	}
	term := attachOnBuild(t, base, env, "far-shell")

	runInShell(t, term, "echo BEFORE-\"\"DROP-42", "BEFORE-DROP-42", shellTimeout)

	breakTheLink(t)

	if err := term.WaitForText("Reconnecting to build", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the client did not say it was dialing the link again: %v\n%s", err, term.Snapshot())
	}
	t.Logf("a pane while the link is being dialed again:\n%s", term.Snapshot())
	if s := term.Screen().Text(); !strings.Contains(s, "BEFORE-DROP-42") {
		t.Fatalf("ASSERTION: the last frame of the far session was thrown away while the link was down. A dropped pipe is not a session that ended.\n%s", term.Snapshot())
	}
	if railCurrentIs(term.Screen(), "home") {
		t.Fatalf("ASSERTION: the client switched away from the pane while the link was being dialed again\n%s", term.Snapshot())
	}

	if err := waitLinkBack(term, 60*time.Second); err != nil {
		t.Fatalf("ASSERTION: the client never got the link back: %v\n%s", err, term.Snapshot())
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return !strings.Contains(s.Text(), "Reconnecting to build")
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the dock still says the link is being dialed after it came back\n%s", term.Snapshot())
	}
	t.Logf("the same pane after the link came back:\n%s", term.Snapshot())

	if s := term.Screen().Text(); !strings.Contains(s, "BEFORE-DROP-42") {
		t.Fatalf("ASSERTION: the pane came back without the history it had before the drop\n%s", term.Snapshot())
	}
	runInShell(t, term, "echo AFTER-REC\"\"ONNECT-99", "AFTER-RECONNECT-99", shellTimeout)

	if out := remoteSessionsListed(t, remote); !strings.Contains(out, "far-shell") {
		t.Fatalf("ASSERTION: the far session did not survive:\n%s", out)
	}
	if out, _ := tuiosCLI(t, base, "ls"); strings.Contains(out, "far-shell") {
		t.Fatalf("ASSERTION: the reconnect made a session on this machine instead of going back to the one on build:\n%s", out)
	}
	noNestedClient(t, "far-shell")
	alive(t, term, "after the link came back")
}

// TestAScrolledPaneIsStillScrolledAfterAReconnect is the part that decides
// whether coming back is worth anything.
//
// A person reading something forty lines back has a place in the history, not a
// distance from the bottom, and the session printed more while the link was
// down. Coming back on a rebuilt pane would put them at the end of a longer
// history, which is the same as losing their place. Coming back on the pane
// they already had, with only the missing rows asked for, keeps it.
func TestAScrolledPaneIsStillScrolledAfterAReconnect(t *testing.T) {
	requireReal(t, "real ssh or sshd")
	base := t.TempDir()
	remote := remoteMachine(t)
	ssh := writeFakeSSHTo(t, base, remote)
	writeOneHostConfig(t, base, tuiosBin)
	env := []string{"TUIOS_SSH=" + ssh}

	if out, err := tuiosCLI(t, remote, "new", "far-scroll", "--detach"); err != nil {
		t.Fatalf("create the far session: %v\n%s", err, out)
	}
	term := attachOnBuild(t, base, env, "far-scroll")
	toggleSidebarViaPalette(t, term)

	const filled = 400
	fillScrollback(t, term, "FAR", filled)

	col, row := paneCell(t, term)
	wheelAt(t, term, col, row, tuitest.MouseWheelUp, 25)
	waitScrolledTo(t, term, "FAR", "the wheel did not scroll back through the far session's history",
		func(n int) bool { return n > 0 && n <= filled-40 })
	before := settledScroll(t, term, "FAR")
	t.Logf("the newest FAR line on screen before the drop is %d", before)

	breakTheLink(t)
	if err := waitLinkBack(term, 60*time.Second); err != nil {
		t.Fatalf("ASSERTION: the client never got the link back: %v\n%s", err, term.Snapshot())
	}
	time.Sleep(2 * time.Second)

	after := newestVisible(term.Screen(), "FAR")
	t.Logf("the newest FAR line on screen after the link came back is %d", after)
	if after != before {
		t.Fatalf("ASSERTION: the view moved across a reconnect: the newest line on screen went from "+
			"FAR-%d-END to FAR-%d-END. A person who was scrolled back must be on the same line when the link comes back.\n%s",
			before, after, term.Snapshot())
	}
	alive(t, term, "after a reconnect under a scrolled pane")
}

// TestAHostThatNeverComesBackGivesUpAndSaysWhy is the "do not paper over a real
// failure with infinite retries" rule on screen.
//
// The machine is made permanently unreachable, so no number of dials can help.
// The client must stop, say what happened and what to do, and put the person
// back on the session they left here. The budget is shortened by the
// environment so the test watches the real give-up rather than a shorter code
// path.
func TestAHostThatNeverComesBackGivesUpAndSaysWhy(t *testing.T) {
	requireReal(t, "real ssh or sshd")
	base := t.TempDir()
	remote := remoteMachine(t)
	ssh := writeFakeSSHTo(t, base, remote)
	writeOneHostConfig(t, base, tuiosBin)
	env := []string{"TUIOS_SSH=" + ssh, "TUIOS_HOST_RECONNECT_BUDGET=8s"}

	if out, err := tuiosCLI(t, remote, "new", "far-gone", "--detach"); err != nil {
		t.Fatalf("create the far session: %v\n%s", err, out)
	}
	term := attachOnBuild(t, base, env, "far-gone")

	dead := "#!/bin/sh\necho 'ssh: connect to host buildbox port 22: No route to host' >&2\nexit 255\n"
	if err := os.WriteFile(ssh, []byte(dead), 0o700); err != nil {
		t.Fatalf("replace the ssh stand-in: %v", err)
	}
	breakTheLink(t)

	if err := term.WaitForText("Reconnecting to build", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the client did not try to get the link back at all: %v\n%s", err, term.Snapshot())
	}
	if err := term.WaitForText("did not come back", 40*time.Second); err != nil {
		t.Fatalf("ASSERTION: the client is still dialing a machine that cannot be reached. Retrying a real failure forever hides it: %v\n%s", err, term.Snapshot())
	}
	t.Logf("after giving up on the host:\n%s", term.Snapshot())
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return !strings.Contains(s.Text(), "Reconnecting to build")
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the dock still says the link is being dialed after the client gave up\n%s", term.Snapshot())
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return railCurrentIs(s, "home")
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the client did not come back to this machine after giving up: %v\n%s", err, term.Snapshot())
	}
	if out := remoteSessionsListed(t, remote); !strings.Contains(out, "far-gone") {
		t.Fatalf("ASSERTION: the far session did not survive:\n%s", out)
	}
	alive(t, term, "after giving up on a host")
}

// TestTheDaemonSaysWhyALinkDropped is the instrumentation.
//
// A keepalive that lapsed, a stream nobody was reading and a dead sshd all used
// to end a link with the same sentence, so nobody could tell which of the three
// fixes to reach for. The listing now carries the count and the reason.
func TestTheDaemonSaysWhyALinkDropped(t *testing.T) {
	requireReal(t, "real ssh or sshd")
	base := t.TempDir()
	remote := remoteMachine(t)
	ssh := writeFakeSSHTo(t, base, remote)
	writeOneHostConfig(t, base, tuiosBin)
	env := []string{"TUIOS_SSH=" + ssh}

	if out, err := tuiosCLI(t, remote, "new", "far-witness", "--detach"); err != nil {
		t.Fatalf("create the far session: %v\n%s", err, out)
	}
	term := attachOnBuild(t, base, env, "far-witness")

	breakTheLink(t)
	if err := waitLinkBack(term, 60*time.Second); err != nil {
		t.Fatalf("the link never came back: %v\n%s", err, term.Snapshot())
	}

	deadline := time.Now().Add(30 * time.Second)
	var last string
	for time.Now().Before(deadline) {
		out, _ := tuiosCLI(t, base, "hosts")
		last = out
		if strings.Contains(out, "the link dropped") {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	if !strings.Contains(last, "the link dropped") {
		t.Fatalf("ASSERTION: the listing does not say the link dropped, so a link that keeps dropping reads as healthy every time it is asked:\n%s", last)
	}
	if !strings.Contains(last, "connecting again") {
		t.Errorf("ASSERTION: the listing does not say what happened to the link:\n%s", last)
	}
	t.Logf("tuios hosts after a drop:\n%s", last)
}

// TestASilentLinkIsFoundAndTheRailStillOpensItsSessions is #720.
//
// After a laptop wakes, the link to a host is an ssh whose TCP connection is
// gone and nobody has noticed. The rail still says the host is up. A click on
// one of its sessions used to freeze the screen while the attach waited on the
// dead pipe, and then fail. A host that was not up dropped the click without a
// word.
//
// First a click on the frozen link is replaced by a click on a session here,
// and the late dial of the first must not pull the person away. Then the
// navigator opens a session on the frozen link and must not freeze the
// screen (#742). Then a click on a session on a link that is frozen and looks up. The
// click asks the daemon to retry the host, which pings the link, finds it
// silent, ends it and dials it again. The session opens on the new link. The
// second half leaves an attached session idle on a frozen link and nobody
// asks: the heartbeat must find it alone, well inside ssh's own forty-five
// seconds, which the fake ssh does not even have.
//
// How it could pass wrongly: the heartbeat alone ends a frozen link too, so
// the click could open the session without the retry it sends. The heartbeat
// pings only after fifteen quiet seconds and then needs two missed pings, at
// least twenty-one seconds after the freeze, so the click is given eighteen.
// The link's control calls also end a link that stops answering, but only
// after three failed calls, and the rail is closed in the second half so no
// listing is polled. The times are logged and the frames saved under
// artifactDir.
func TestASilentLinkIsFoundAndTheRailStillOpensItsSessions(t *testing.T) {
	requireReal(t, "real ssh or sshd")
	base := t.TempDir()
	remote := remoteMachine(t)
	spareDown := filepath.Join(base, "spare-down")
	ssh := writeSpareSSH(t, base, writeFakeSSHTo(t, base, remote), spareDown)
	writeOneHostConfig(t, base, tuiosBin)
	appendSpareHost(t, base, tuiosBin)
	env := []string{"TUIOS_SSH=" + ssh}

	for _, name := range []string{"far-quiet", "far-other"} {
		if out, err := tuiosCLI(t, remote, "new", name, "--detach"); err != nil {
			t.Fatalf("create the far session %s: %v\n%s", name, err, out)
		}
	}
	if out, err := tuiosCLIEnv(t, base, env, "new", "elsewhere", "--detach", "--cwd", t.TempDir()); err != nil {
		t.Fatalf("create the second local session: %v\n%s", err, out)
	}
	term := startIn(t, base, startOpts{args: []string{"new", "home"}, env: env})
	waitBoot(t, term)
	toggleSidebarViaPalette(t, term)
	railShows(t, term, "far-quiet")
	art := artifactDir(t)
	save := func(name string) {
		if err := os.WriteFile(filepath.Join(art, name), []byte(term.Snapshot()), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	railShows(t, term, "elsewhere")
	freezeTheLink(t)
	clickRailSession(t, term, "far-quiet")
	if err := term.WaitForText("Connecting to build", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: a click on a session of a frozen host shows nothing: %v\n%s", err, term.Snapshot())
	}
	clickRailSession(t, term, "elsewhere")
	waitRailCurrent(t, term, "elsewhere")
	if err := term.WaitFor(func(s tuitest.Screen) bool { return railCurrentIs(s, "far-quiet") }, 15*time.Second); err == nil {
		t.Fatalf("ASSERTION: the click the person replaced pulled them off the session they chose after it\n%s", term.Snapshot())
	}
	if !railCurrentIs(term.Screen(), "elsewhere") {
		t.Fatalf("ASSERTION: the client left the session the person chose\n%s", term.Snapshot())
	}
	save("replaced-click.txt")

	freezeTheLink(t)
	openNavigator(t, term, "far-quiet")
	sendKeys(t, term, "/")
	if err := term.SendKeys("far-quiet"); err != nil {
		t.Fatalf("type the query: %v", err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool { return strings.Count(s.Text(), "far-quiet") >= 2 }, uiTimeout); err != nil {
		t.Fatalf("the navigator search never showed far-quiet: %v\n%s", err, term.Snapshot())
	}
	start := time.Now()
	sendKeys(t, term, tuitest.Enter)
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		text := s.Text()
		return strings.Contains(text, "Connecting to build") || strings.Contains(text, "Reconnecting to build")
	}, 5*time.Second); err != nil {
		t.Fatalf("ASSERTION: the navigator froze on a session of a frozen host: %v\n%s", err, term.Snapshot())
	}
	save("navigator-waits.txt")
	if err := term.WaitFor(func(s tuitest.Screen) bool { return railCurrentIs(s, "far-quiet") }, 18*time.Second); err != nil {
		t.Fatalf("ASSERTION: the session the navigator asked for on a frozen host never opened: %v\n%s", err, term.Snapshot())
	}
	t.Logf("the navigator opened the session on a frozen link after %v", time.Since(start).Round(100*time.Millisecond))
	save("navigator-opened.txt")
	clickRailSession(t, term, "elsewhere")
	waitRailCurrent(t, term, "elsewhere")

	freezeTheLink(t)
	start = time.Now()
	clickRailSession(t, term, "far-quiet")
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		text := s.Text()
		return strings.Contains(text, "Connecting to build") || strings.Contains(text, "Reconnecting to build")
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: a click on a session of a frozen host shows nothing: %v\n%s", err, term.Snapshot())
	}
	save("click-waits.txt")
	if err := term.WaitFor(func(s tuitest.Screen) bool { return railCurrentIs(s, "far-quiet") }, 18*time.Second); err != nil {
		t.Fatalf("ASSERTION: the session on a frozen host never opened after a click: %v\n%s", err, term.Snapshot())
	}
	t.Logf("a click on a frozen link opened the session after %v", time.Since(start).Round(100*time.Millisecond))
	save("click-opened.txt")
	runInShell(t, term, "echo AFTER-CL\"\"ICK-7", "AFTER-CLICK-7", shellTimeout)

	toggleSidebarViaPalette(t, term)
	freezeTheLink(t)
	start = time.Now()
	if err := term.WaitForText("Reconnecting to build", 40*time.Second); err != nil {
		t.Fatalf("ASSERTION: nothing found an idle frozen link in 40 seconds: %v\n%s", err, term.Snapshot())
	}
	t.Logf("the heartbeat found an idle frozen link after %v", time.Since(start).Round(100*time.Millisecond))
	save("idle-found.txt")
	if err := waitLinkBack(term, 30*time.Second); err != nil {
		t.Fatalf("ASSERTION: the link did not come back after the heartbeat ended it: %v\n%s", err, term.Snapshot())
	}
	t.Logf("the link was back after %v", time.Since(start).Round(100*time.Millisecond))
	save("idle-back.txt")
	runInShell(t, term, "echo AFTER-ID\"\"LE-8", "AFTER-IDLE-8", shellTimeout)
	if out, _ := tuiosCLI(t, base, "hosts"); !strings.Contains(out, "stopped answering") {
		t.Errorf("ASSERTION: the listing does not say the host stopped answering:\n%s", out)
	}
	alive(t, term, "after two frozen links")

	toggleSidebarViaPalette(t, term)
	railShows(t, term, "spare")
	drops := hostDrops(t, base, "build")
	if err := os.WriteFile(spareDown, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	freezeTheLink(t)
	start = time.Now()
	clickRailSessionUnder(t, term, "spare", "far-other")
	deadline := time.Now().Add(45 * time.Second)
	pace := newPollPace(500 * time.Millisecond)
	for hostDrops(t, base, "build") == drops {
		if time.Now().After(deadline) {
			t.Fatalf("the link to build never dropped under the waiting click\n%s", term.Snapshot())
		}
		pace.wait()
	}
	t.Logf("the attached link dropped %v after the freeze, with the click waiting", time.Since(start).Round(100*time.Millisecond))
	time.Sleep(3 * time.Second)
	alive(t, term, "after the attached link dropped while a click waited")
	save("drop-under-click.txt")
	if err := os.Remove(spareDown); err != nil {
		t.Fatal(err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		r := railRowUnder(s, "spare", "far-other")
		return r >= 0 && strings.HasPrefix(s.Line(r), "▎")
	}, 45*time.Second); err != nil {
		hosts, _ := tuiosCLI(t, base, "hosts")
		log, _ := os.ReadFile(filepath.Join(xdgDir(base, "XDG_STATE_HOME"), "tuios", "daemon.log"))
		t.Fatalf("ASSERTION: the click never landed once spare was back: %v\n%s\n%s\n%s", err, term.Snapshot(), hosts, log)
	}
	save("click-landed-after-drop.txt")
	runInShell(t, term, "echo AFTER-SP\"\"ARE-9", "AFTER-SPARE-9", shellTimeout)
	alive(t, term, "after the click landed")
}

func writeSpareSSH(t *testing.T, dir, inner, down string) string {
	t.Helper()
	path := filepath.Join(dir, "fake-ssh-spare")
	body := "#!/bin/sh\nfor a in \"$@\"; do\n  case \"$a\" in *@sparebox) [ -e '" + down + "' ] && {\n" +
		"    echo 'ssh: connect to host sparebox port 22: No route to host' >&2; exit 255; } ;;\n  esac\ndone\n" +
		"exec '" + inner + "' \"$@\"\n"
	if err := os.WriteFile(path, []byte(body), 0o700); err != nil {
		t.Fatalf("write the ssh stand-in: %v", err)
	}
	return path
}

func appendSpareHost(t *testing.T, base, tuiosPath string) {
	t.Helper()
	path := filepath.Join(base, "XDG_CONFIG_HOME", "tuios", "config.toml")
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatalf("open config: %v", err)
	}
	defer f.Close()
	if _, err := f.WriteString("\n[hosts.spare]\naddr = \"someone@sparebox\"\ncommand = \"" + tuiosPath + "\"\nconnect_timeout = 5\n"); err != nil {
		t.Fatalf("write config: %v", err)
	}
}

func hostDrops(t *testing.T, base, host string) int {
	t.Helper()
	out, _ := tuiosCLI(t, base, "call", "list-hosts")
	var res struct {
		Hosts []struct {
			Host  string `json:"host"`
			Drops int    `json:"drops"`
		} `json:"hosts"`
	}
	_ = json.Unmarshal([]byte(out), &res)
	for _, h := range res.Hosts {
		if h.Host == host {
			return h.Drops
		}
	}
	return 0
}

func railRowUnder(s tuitest.Screen, host, session string) int {
	_, rows := s.Size()
	in := false
	for r := range rows {
		line := s.Line(r)
		if c := strings.Index(line, "▾ "); c >= 0 && c < sidebarBand {
			in = strings.HasPrefix(strings.TrimSpace(line[c+len("▾ "):]), host+" ")
			continue
		}
		if c := strings.Index(line, session); in && c >= 0 && c < sidebarBand {
			return r
		}
	}
	return -1
}

func clickRailSessionUnder(t *testing.T, term *tuitest.Terminal, host, session string) {
	t.Helper()
	r := railRowUnder(term.Screen(), host, session)
	if r < 0 {
		t.Fatalf("no row %s under %s:\n%s", session, host, term.Snapshot())
	}
	mouseClick(t, term, 3, r, tuitest.MouseLeft, 0)
}

func TestCopyAndWheelSurviveSiblingCloseDuringReconnect(t *testing.T) {
	requireReal(t, "local pipe reconnect")
	base, remote := t.TempDir(), remoteMachine(t)
	gate := filepath.Join(base, "link-down")
	ssh := writeGatedFakeSSH(t, base, remote, gate)
	writeConfig(t, base, copyCursorConfig+"[hosts.build]\naddr = \"fixture\"\ncommand = \""+tuiosBin+"\"\nconnect_timeout = 5\n")
	const sess = "far-copy"
	startHandoffDaemon(t, remote)
	newCommandWindow(t, remote, sess, "rows", false, "sh", "-c", `printf 'FAR-%d-END\n' $(seq 1 400); exec sleep 600`)
	sibling := newHiddenPane(t, remote, sess, "sibling", "sleep", "600")
	opts := copyColorOpts
	opts.cols, opts.rows = 120, 40
	opts.args = []string{"attach", "--host", "build", sess}
	opts.env = append(opts.env, "TUIOS_SSH="+ssh)
	wheel := startIn(t, base, opts)
	out := &lockedBuffer{}
	opts.out = out
	term := startIn(t, base, opts)
	for _, client := range []*tuitest.Terminal{wheel, term} {
		if err := client.WaitForText("FAR-400-END", bootTimeout); err != nil {
			t.Fatal(client.Snapshot())
		}
	}
	col, row := paneCell(t, wheel)
	wheelAt(t, wheel, col, row, tuitest.MouseWheelUp, 25)
	waitScrolledTo(t, wheel, "FAR", "wheel", func(n int) bool { return n > 0 && n < 360 })
	before := settledScroll(t, wheel, "FAR")
	enterCopyModeHere(t, term, "select rows before reconnect")
	sendEach(t, term, "g", "g", "V", "j", "j")
	if err := term.WaitForText("FAR-1-END", uiTimeout); err != nil {
		t.Fatal(term.Snapshot())
	}
	cutTheLink(t, gate)
	waitNoClientOn(t, remote, sess)
	mustCall(t, remote, "close-window", map[string]any{"session": sess, "window": sibling})
	openTheLink(t, gate)
	waitUntil(t, "both clients reattach", bootTimeout, func() (bool, string) {
		counts := clientCounts(remote)
		return counts[sess] == 2, fmt.Sprint(counts)
	})
	if after := settledScroll(t, wheel, "FAR"); after != before {
		t.Errorf("wheel moved from %d to %d", before, after)
	}
	from := len(clipboardWrites(out))
	sendKeys(t, term, tuitest.Enter)
	waitClipboardSequence(t, term, out, from, "FAR-1-END\nFAR-2-END\nFAR-3-END")
}
