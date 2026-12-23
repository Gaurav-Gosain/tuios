package tuie2e

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"

	"tuios.dev/shot"
)

const wholeFrame = 1000

type swapTape struct {
	mu     sync.Mutex
	chunks []swapChunk
}

type swapChunk struct {
	at   time.Time
	data []byte
}

func (s *swapTape) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.chunks = append(s.chunks, swapChunk{at: time.Now(), data: bytes.Clone(p)})
	return len(p), nil
}

func (s *swapTape) mark() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.chunks)
}

func (s *swapTape) since(from int) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	var b bytes.Buffer
	for _, c := range s.chunks[from:] {
		b.Write(c.data)
	}
	return b.Bytes()
}

func (s *swapTape) chunksAfter(at time.Time) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var b strings.Builder
	for _, c := range s.chunks {
		if d := c.at.Sub(at); d > -500*time.Millisecond && d < 3*time.Second {
			fmt.Fprintf(&b, "%+v %d %.60q\n", d.Round(time.Millisecond), len(c.data), c.data)
		}
	}
	return b.String()
}

func (s *swapTape) gapAround(at time.Time) (last, first time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.chunks {
		if c.at.Before(at) {
			last = c.at
		} else if first.IsZero() && len(c.data) >= wholeFrame {
			first = c.at
		}
	}
	return last, first
}

type swapFleet struct {
	base, remote string
	env          []string
}

func newSwapFleet(t *testing.T, conf string) swapFleet {
	t.Helper()
	f := swapFleet{base: t.TempDir(), remote: remoteMachine(t)}
	f.env = []string{"TUIOS_SSH=" + writeFakeSSHTo(t, f.base, f.remote)}
	writeOneHostConfig(t, f.base, tuiosBin)
	if conf != "" {
		path := filepath.Join(f.base, "XDG_CONFIG_HOME", "tuios", "config.toml")
		old, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(old, "\n"+conf...), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	startHandoffDaemon(t, f.remote)
	startHandoffDaemon(t, f.base, f.env...)
	return f
}

func (f swapFleet) attach(t *testing.T, far string, tape *swapTape, env ...string) *tuitest.Terminal {
	t.Helper()
	if out, err := tuiosCLI(t, f.remote, "new", far, "--detach"); err != nil {
		t.Fatalf("create the far session: %v\n%s", err, out)
	}
	term := startIn(t, f.base, startOpts{args: []string{"new", "home"}, env: append(env, f.env...), out: tape})
	waitBoot(t, term)
	toggleSidebarViaPalette(t, term)
	railShows(t, term, far)
	clickRailSession(t, term, far)
	waitRailCurrent(t, term, far)
	return term
}

func upgradeTo(t *testing.T, base, bin string) {
	t.Helper()
	if out, err := handoffCLI(t, base, 90*time.Second, "daemon", "upgrade", "--binary", bin); err != nil {
		t.Fatalf("tuios daemon upgrade failed: %v\n%s", err, out)
	}
}

func watchExec(t *testing.T, term *tuitest.Terminal) (at func() time.Time) {
	t.Helper()
	pid, own := term.Pid(), processExe(term.Pid())
	seen, stop := make(chan time.Time, 1), make(chan struct{})
	t.Cleanup(func() { close(stop) })
	tick := time.NewTicker(2 * time.Millisecond)
	go func() {
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case now := <-tick.C:
				if exe := processExe(pid); exe != own && exe != "" {
					seen <- now
					return
				}
			}
		}
	}()
	return func() time.Time {
		t.Helper()
		select {
		case now := <-seen:
			return now
		case <-time.After(uiTimeout):
			t.Fatal("the window never changed its program")
			return time.Time{}
		}
	}
}

func awaitBuild(t *testing.T, term *tuitest.Terminal, bin string) {
	t.Helper()
	pid := term.Pid()
	waitUntil(t, "the window never ran the new build", 40*time.Second, func() (bool, string) {
		if code, exited := term.ExitCode(); exited {
			t.Fatalf("ASSERTION: the window ended with code %d in place of running the new build\n%s", code, term.Snapshot())
		}
		return processExe(pid) == bin, "pid " + fmt.Sprint(pid) + " runs " + processCommand(t, pid) + "\n" + term.Snapshot()
	})
}

func staysOnBuild(t *testing.T, term *tuitest.Terminal, bin, while string, within time.Duration) {
	t.Helper()
	pid, end := term.Pid(), time.Now().Add(within)
	waitUntil(t, "the time to watch the window never passed", within+uiTimeout, func() (bool, string) {
		if exe := processExe(pid); exe != bin {
			t.Fatalf("ASSERTION: the window runs %s %s, want %s\n%s", exe, while, bin, term.Snapshot())
		}
		return time.Now().After(end), "watching"
	})
}

func saveSwapFrame(t *testing.T, term *tuitest.Terminal, name string) {
	t.Helper()
	dir := artifactDir(t)
	savePNG(t, term.Screen(), shot.XTermPalette(), dir, name)
	if err := os.WriteFile(filepath.Join(dir, name+".txt"), []byte(term.Snapshot()), 0o644); err != nil {
		t.Fatal(err)
	}
}

var leavesTheScreen = regexp.MustCompile("\x1b\\[\\?1049[lh]|\x1b\\[\\?47l|\x1b\\[!p|tuios starts|Connecting to|Reconnecting to|Waiting for the daemon|not connected|\x1bc")

func noFlash(t *testing.T, tape *swapTape, from int) {
	t.Helper()
	if hit := leavesTheScreen.Find(tape.since(from)); hit != nil {
		t.Errorf("ASSERTION: the swap wrote %q, and the person sees it between the two programs", hit)
	}
}

func reportGap(t *testing.T, tape *swapTape, at time.Time, name string) {
	t.Helper()
	waitUntil(t, "the new build never drew a frame", uiTimeout, func() (bool, string) {
		_, first := tape.gapAround(at)
		return !first.IsZero(), tape.chunksAfter(at)
	})
	last, first := tape.gapAround(at)
	if err := os.WriteFile(filepath.Join(artifactDir(t), name+"-writes.txt"), []byte(tape.chunksAfter(at)), 0o644); err != nil {
		t.Fatal(err)
	}
	line := fmt.Sprintf("%s: last old frame to first new frame %s\n", name, first.Sub(last).Round(time.Millisecond))
	t.Log(line)
	if err := os.WriteFile(filepath.Join(artifactDir(t), name+"-gap.txt"), []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestRemoteWindowFollowsTheLocalUpgrade upgrades the daemon of this machine
// twice while the window shows a session of another machine. Each time the
// window runs the new local build, on the same terminal, and is back on the
// far session, scrolled where it was. Nothing of the shell shows between.
//
// A client that ended and was started again by hand would show the same frame,
// so each test here reads the binary and the command line of one pid. The
// negative controls are in NEGATIVE_CONTROLS.md.
func TestRemoteWindowFollowsTheLocalUpgrade(t *testing.T) {
	requireReal(t, "live upgrade execs a new binary")
	first, second := newerTuios(t), stampedTuios(t, "v99.2.0")
	f := newSwapFleet(t, "")
	tape := &swapTape{}
	term := f.attach(t, "far-work", tape)
	runInShell(t, term, "for i in $(seq 1 200); do echo LINE-$i; done; echo DO\"\"NE", "DONE", shellTimeout)
	wheelAt(t, term, 60, 10, tuitest.MouseWheelUp, 6)
	if err := term.WaitFor(func(s tuitest.Screen) bool { return !strings.Contains(s.Text(), "DONE") }, uiTimeout); err != nil {
		t.Fatalf("the wheel did not scroll the pane: %v\n%s", err, term.Snapshot())
	}
	settled(t, term, "no sign on screen says the scroll is done", insertGuard)
	top := firstLineNumber(term.Screen())
	saveSwapFrame(t, term, "remote-before")

	for i, bin := range []string{first, second} {
		from, at := tape.mark(), watchExec(t, term)
		upgradeTo(t, f.base, bin)
		awaitBuild(t, term, bin)
		reportGap(t, tape, at(), fmt.Sprintf("remote-%d", i+1))
		if cmd := processCommand(t, term.Pid()); !strings.Contains(cmd, "--host=build") || !strings.HasSuffix(cmd, " far-work") {
			t.Errorf("ASSERTION: the new build was started with %q, want the same host and session", cmd)
		}
		waitUntil(t, "the window did not come back to the far session where it was", uiTimeout, func() (bool, string) {
			s := term.Screen()
			return railCurrentIs(s, "far-work") && firstLineNumber(s) == top, fmt.Sprintf("top line %d, want %d\n%s", firstLineNumber(s), top, term.Snapshot())
		})
		noFlash(t, tape, from)
		if strings.Contains(term.Screen().Text(), "daemon upgrade") {
			t.Errorf("ASSERTION: the swap talks about the build of the far machine, which did not change\n%s", term.Snapshot())
		}
	}
	saveSwapFrame(t, term, "remote-after")
	runInShell(t, term, "echo AFTER-\"\"SWAP", "AFTER-SWAP", shellTimeout)
	if out := remoteSessionsListed(t, f.remote); !strings.Contains(out, "far-work") {
		t.Errorf("the far session is gone:\n%s", out)
	}
}

func firstLineNumber(s tuitest.Screen) int {
	n := -1
	if m := regexp.MustCompile(`LINE-(\d+)`).FindStringSubmatch(s.Text()); m != nil {
		_, _ = fmt.Sscan(m[1], &n)
	}
	return n
}

// TestRemoteUpgradeKeepsTheWindowBuild upgrades the far daemon only. The
// window gets the link back and keeps its own build: the far machine names a
// binary to its own clients, and this machine must never run it.
func TestRemoteUpgradeKeepsTheWindowBuild(t *testing.T) {
	requireReal(t, "live upgrade execs a new binary")
	newer := newerTuios(t)
	f := newSwapFleet(t, "")
	term := f.attach(t, "far-only", &swapTape{})
	own := processExe(term.Pid())
	upgradeTo(t, f.remote, newer)
	waitUntil(t, "the far daemon never ran the new build", uiTimeout, func() (bool, string) {
		v := fmt.Sprint(mustCall(t, f.remote, "hello", map[string]any{})["daemon_version"])
		return v == newerVersion, v
	})
	if err := waitLinkBack(term, 60*time.Second); err != nil {
		t.Fatalf("the link never came back: %v\n%s", err, term.Snapshot())
	}
	staysOnBuild(t, term, own, "after an upgrade of the far machine only", 5*time.Second)
	runInShell(t, term, "echo STILL-\"\"HERE", "STILL-HERE", shellTimeout)
}

// TestWindowKeepsItsPlaceAcrossTheSwap leaves the agents view open on the
// second agent, with a reply half written and a long paste in it, and
// upgrades. The new build shows the same view, the same agent and the same
// draft, and the next key goes where the cursor was.
func TestWindowKeepsItsPlaceAcrossTheSwap(t *testing.T) {
	requireReal(t, "live upgrade execs a new binary")
	newer := newerTuios(t)
	base := t.TempDir()
	useShippedLooks(base)
	startHandoffDaemon(t, base)
	for _, s := range []string{"home", "alpha", "docs"} {
		if out, err := tuiosCLI(t, base, "new", s, "--detach"); err != nil {
			t.Fatalf("create session %s: %v\n%s", s, err, out)
		}
	}
	for _, s := range []string{"alpha", "docs"} {
		for _, args := range [][]string{
			{"set-window", "-s", s, "-w", "0", "--name", s + "-cli"},
			{"set-agent-state", "idle", "-s", s, "-w", s + "-cli", "--harness", "claude-code"},
		} {
			if out, err := tuiosCLI(t, base, args...); err != nil {
				t.Fatalf("%v: %v\n%s", args, err, out)
			}
		}
	}
	tape := &swapTape{}
	term := startIn(t, base, startOpts{args: []string{"attach", "home"}, cols: 160, rows: 50, shippedLooks: true, out: tape,
		env: []string{"TERM=xterm-256color", "COLORTERM=truecolor", "TUIOS_KITTY_GRAPHICS=0"}})
	if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 1 }, bootTimeout); err != nil {
		t.Fatalf("client never attached: %v\n%s", err, term.Snapshot())
	}
	windowManagementMode(t, term)
	sendKeys(t, term, tuitest.Ctrl('b'), "i")
	waitText(t, term, "the closed reply area", "Write a reply.")
	first := "alpha-cli"
	if strings.Contains(term.Screen().Text(), "Reply to alpha-cli") {
		first = "docs-cli"
	}
	sendKeys(t, term, "j")
	waitText(t, term, "the second agent", "Reply to "+first)
	row, col := findText(t, term, "Write a reply.")
	mouseClick(t, term, col, row, tuitest.MouseLeft, 0)
	waitText(t, term, "the open reply editor", "Type your reply.")
	sendKeys(t, term, "half a thought ")
	if err := term.Type("\x1b[200~" + strings.Repeat("pasted line\n", 40) + "\x1b[201~"); err != nil {
		t.Fatal(err)
	}
	waitText(t, term, "the paste in the draft", "half a thought", "Pasted text #1")
	sendKeys(t, term, " tail")
	waitText(t, term, "the end of the draft", "tail")
	saveSwapFrame(t, term, "agents-before")

	from, at := tape.mark(), watchExec(t, term)
	upgradeTo(t, base, newer)
	awaitBuild(t, term, newer)
	reportGap(t, tape, at(), "agents")
	waitText(t, term, "the draft after the swap", "Reply to "+first, "half a thought", "Pasted text #1", "tail")
	noFlash(t, tape, from)
	for _, half := range []string{"Reading..."} {
		if bytes.Contains(tape.since(from), []byte(half)) {
			t.Errorf("ASSERTION: the new build showed %q before the view was ready", half)
		}
	}
	saveSwapFrame(t, term, "agents-after")
	sendKeys(t, term, "-end")
	waitText(t, term, "a key typed at the kept cursor", "tail-end")
}

// TestSwapWaitsForAGoodMoment upgrades while the person is in the middle of
// something. The window keeps its build until that ends, and then runs the
// new one with no further step.
func TestSwapWaitsForAGoodMoment(t *testing.T) {
	requireReal(t, "live upgrade execs a new binary")
	newer := newerTuios(t)
	for _, tc := range []struct {
		name  string
		begin func(t *testing.T, term *tuitest.Terminal)
		end   func(t *testing.T, term *tuitest.Terminal, tape *swapTape)
	}{
		{
			"palette",
			func(t *testing.T, term *tuitest.Terminal) {
				sendKeys(t, term, tuitest.Ctrl('p'))
				waitText(t, term, "the palette", paletteTitle)
			},
			func(t *testing.T, term *tuitest.Terminal, _ *swapTape) { sendKeys(t, term, tuitest.Esc) },
		},
		{
			"selection",
			func(t *testing.T, term *tuitest.Terminal) {
				runInShell(t, term, "seq -f L-%g 1 1500; echo EN\"\"D", "END", shellTimeout)
				sendKeys(t, term, tuitest.Ctrl('b'), "[")
				sendKeys(t, term, "k", "k", "V")
				waitText(t, term, "the selection", "extend")
			},
			func(t *testing.T, term *tuitest.Terminal, tape *swapTape) {
				sendKeys(t, term, "y")
				waitUntil(t, "the selection made before the upgrade was not copied after it", uiTimeout, func() (bool, string) {
					return bytes.Contains(tape.since(0), []byte("TC0xNTAw")), term.Snapshot()
				})
			},
		},
		{
			"drag",
			func(t *testing.T, term *tuitest.Terminal) {
				if err := term.Type("\x1b[<0;61;11M\x1b[<32;65;12M"); err != nil {
					t.Fatal(err)
				}
			},
			func(t *testing.T, term *tuitest.Terminal, _ *swapTape) {
				if err := term.Type("\x1b[<0;65;12m"); err != nil {
					t.Fatal(err)
				}
				sendKeys(t, term, tuitest.Esc)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := t.TempDir()
			startHandoffDaemon(t, base)
			sess := "e2e-moment-" + tc.name
			newCommandWindow(t, base, sess, "shell", false, "sh")
			tape := &swapTape{}
			term := startIn(t, base, startOpts{args: []string{"attach", sess}, out: tape})
			if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 1 }, bootTimeout); err != nil {
				t.Fatalf("never attached: %v\n%s", err, term.Snapshot())
			}
			windowManagementMode(t, term)
			enterTerminalMode(t, term)
			own := processExe(term.Pid())
			tc.begin(t, term)
			upgradeTo(t, base, newer)
			staysOnBuild(t, term, own, "in the middle of a "+tc.name, 4*time.Second)
			tc.end(t, term, tape)
			awaitBuild(t, term, newer)
		})
	}
}

// TestKeysTypedAcrossTheSwapArrive types one key every 60 ms from before the
// upgrade until after it, on a session of this machine and on one of another.
// Every key reaches the shell, in order, although the connection ends in the
// middle.
func TestKeysTypedAcrossTheSwapArrive(t *testing.T) {
	requireReal(t, "live upgrade execs a new binary")
	newer := newerTuios(t)
	t.Run("local", func(t *testing.T) {
		base := t.TempDir()
		startHandoffDaemon(t, base)
		newCommandWindow(t, base, "e2e-typing", "shell", false, "sh")
		term := startIn(t, base, startOpts{args: []string{"attach", "e2e-typing"}})
		if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 1 }, bootTimeout); err != nil {
			t.Fatalf("never attached: %v\n%s", err, term.Snapshot())
		}
		windowManagementMode(t, term)
		enterTerminalMode(t, term)
		typeAcross(t, term, base, newer)
	})
	t.Run("remote", func(t *testing.T) {
		f := newSwapFleet(t, "")
		term := f.attach(t, "far-typing", &swapTape{})
		runInShell(t, term, "echo READ\"\"Y", "READY", shellTimeout)
		typeAcross(t, term, f.base, newer)
	})
}

func typeAcross(t *testing.T, term *tuitest.Terminal, base, newer string) {
	t.Helper()
	sendKeys(t, term, "echo ")
	done := make(chan error, 1)
	go func() {
		out, err := handoffCLI(t, base, 90*time.Second, "daemon", "upgrade", "--binary", newer)
		if err != nil {
			err = fmt.Errorf("%w: %s", err, out)
		}
		done <- err
	}()
	var want strings.Builder
	var upgraded time.Time
	tick := time.NewTicker(60 * time.Millisecond)
	defer tick.Stop()
	for i := 0; upgraded.IsZero() || time.Since(upgraded) < 2*time.Second; i++ {
		<-tick.C
		k := string(rune('a' + i%26))
		want.WriteString(k)
		if err := term.SendKeys(k); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("the upgrade failed: %v", err)
			}
			upgraded = time.Now()
		default:
		}
	}
	awaitBuild(t, term, newer)
	sendKeys(t, term, tuitest.Enter)
	waitUntil(t, "keys typed across the upgrade were lost", uiTimeout, func() (bool, string) {
		got := paneText(term.Screen())
		return strings.Count(got, want.String()) >= 2, "want " + want.String() + " twice in\n" + got
	})
}

func paneText(s tuitest.Screen) string {
	var b strings.Builder
	for _, line := range strings.Split(s.Text(), "\n") {
		if from, to := strings.LastIndex(strings.TrimRight(line, " │"), "│"), strings.LastIndex(line, "│"); from >= 0 && to > from {
			b.WriteString(strings.TrimSpace(line[from+len("│") : to]))
		}
	}
	return b.String()
}

func wrapTuios(t *testing.T, bin, body string) string {
	t.Helper()
	path := filepath.Join(ownerOnlyDir(t, t.TempDir(), "wrap"), "tuios")
	script := "#!/bin/sh\n" + body + "\nexec " + posixQuote(bin) + " \"$@\"\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestSwapThatCannotWorkLeavesTheWindow gives the window a build that does not
// start, and one that cannot reach the host. The person keeps a window that
// works, and reads what happened. A window started on the host by its own
// command has no session to fall back to: it gives the shell back, and says
// how to attach again.
func TestSwapThatCannotWorkLeavesTheWindow(t *testing.T) {
	requireReal(t, "live upgrade execs a new binary")
	newer := newerTuios(t)
	const mark = "E2E_THIS_IS_THE_WINDOW"
	t.Run("does not start", func(t *testing.T) {
		f := newSwapFleet(t, "")
		term := f.attach(t, "far-broken", &swapTape{}, mark+"=1")
		own := processExe(term.Pid())
		upgradeTo(t, f.base, wrapTuios(t, newer, "[ -n \"$"+mark+"\" ] && exit 126"))
		waitText(t, term, "what happened", "The new tuios does not start. Install it again.")
		staysOnBuild(t, term, own, "although the new build does not start", 2*time.Second)
		saveSwapFrame(t, term, "new-build-does-not-start")
		runInShell(t, term, "echo OLD-\"\"WORKS", "OLD-WORKS", shellTimeout)
	})
	lost := "for a; do shift; [ \"$a\" = --host=build ] && a=--host=gone; set -- \"$@\" \"$a\"; done"
	t.Run("cannot reach the host", func(t *testing.T) {
		f := newSwapFleet(t, "")
		term := f.attach(t, "far-lost", &swapTape{})
		upgradeTo(t, f.base, wrapTuios(t, newer, lost))
		awaitBuild(t, term, newer)
		waitRailCurrent(t, term, "home")
		waitText(t, term, "what happened", "did not open again")
		saveSwapFrame(t, term, "host-does-not-answer")
	})
	t.Run("cannot reach the host and has no session here", func(t *testing.T) {
		f := newSwapFleet(t, "")
		if out, err := tuiosCLI(t, f.remote, "new", "far-direct", "--detach"); err != nil {
			t.Fatalf("create the far session: %v\n%s", err, out)
		}
		tape := &swapTape{}
		term := startIn(t, f.base, startOpts{args: []string{"attach", "--host", "build", "far-direct"}, env: f.env, out: tape})
		if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 1 }, bootTimeout); err != nil {
			t.Fatalf("never attached to the far session: %v\n%s", err, term.Snapshot())
		}
		from := tape.mark()
		upgradeTo(t, f.base, wrapTuios(t, newer, lost))
		code, err := term.WaitExit(60 * time.Second)
		if err != nil || code == 0 {
			t.Fatalf("ASSERTION: the window ended with code %d, %v, want a failure\n%s", code, err, term.Snapshot())
		}
		waitText(t, term, "what happened", "could not open session 'far-direct'", "tuios attach --host")
		if out := tape.since(from); !bytes.Contains(out, []byte("\x1b[?1049l")) || !bytes.Contains(out, []byte("\x1b[?1003l")) {
			t.Error("ASSERTION: the shell came back with the alternate screen or the mouse still on")
		}
		saveSwapFrame(t, term, "no-session-to-return-to")
	})
}

// TestRemoteWindowKeepsItsBuildWhenToldTo turns daemon.client_follows_upgrade
// off. The window on a far session keeps its build after a local upgrade.
func TestRemoteWindowKeepsItsBuildWhenToldTo(t *testing.T) {
	requireReal(t, "live upgrade execs a new binary")
	newer := newerTuios(t)
	f := newSwapFleet(t, "[daemon]\nclient_follows_upgrade = false\n")
	term := f.attach(t, "far-off", &swapTape{})
	own := processExe(term.Pid())
	upgradeTo(t, f.base, newer)
	if err := waitLinkBack(term, 60*time.Second); err != nil {
		t.Fatalf("the link never came back: %v\n%s", err, term.Snapshot())
	}
	staysOnBuild(t, term, own, "with client_follows_upgrade off", 4*time.Second)
	runInShell(t, term, "echo STILL-\"\"OLD", "STILL-OLD", shellTimeout)
}
