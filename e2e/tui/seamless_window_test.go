package tuie2e

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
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
	return f.attachUnder(t, nil, far, tape, env...)
}

func (f swapFleet) attachUnder(t *testing.T, wrap []string, far string, tape *swapTape, env ...string) *tuitest.Terminal {
	t.Helper()
	if out, err := tuiosCLI(t, f.remote, "new", far, "--detach"); err != nil {
		t.Fatalf("create the far session: %v\n%s", err, out)
	}
	term := startIn(t, f.base, startOpts{args: []string{"new", "home"}, env: append(env, f.env...), out: tape, wrap: wrap})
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

type proc struct {
	pid, parent int
	dead        bool
	args        string
}

func procsUnder(t *testing.T, parent int) []proc {
	t.Helper()
	out, err := exec.Command("ps", "-A", "-o", "pid=,ppid=,stat=,args=").Output()
	if err != nil {
		t.Fatalf("ps: %v", err)
	}
	var all []proc
	for line := range strings.Lines(string(out)) {
		f := strings.Fields(line)
		if len(f) < 3 || f[1] != strconv.Itoa(parent) {
			continue
		}
		pid, _ := strconv.Atoi(f[0])
		all = append(all, proc{pid: pid, parent: parent, dead: strings.HasPrefix(f[2], "Z"), args: strings.Join(f[3:], " ")})
	}
	return all
}

const waitingParent = "__window-parent"

func windowPID(t *testing.T, term *tuitest.Terminal) int {
	t.Helper()
	return windowUnder(t, term.Pid())
}

func windowUnder(t *testing.T, pid int) int {
	t.Helper()
	if kids := procsUnder(t, pid); len(kids) == 1 && strings.Contains(processCommand(t, pid), waitingParent) {
		return kids[0].pid
	}
	return pid
}

func watchStart(t *testing.T, term *tuitest.Terminal) (at func() time.Time) {
	t.Helper()
	pid := term.Pid()
	before := procsUnder(t, pid)
	seen, stop := make(chan time.Time, 1), make(chan struct{})
	t.Cleanup(func() { close(stop) })
	tick := time.NewTicker(5 * time.Millisecond)
	go func() {
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case now := <-tick.C:
				for _, p := range procsUnder(t, pid) {
					if strings.Contains(p.args, " attach ") && !slices.ContainsFunc(before, func(b proc) bool { return b.pid == p.pid }) {
						seen <- now
						return
					}
				}
			}
		}
	}()
	return func() time.Time {
		t.Helper()
		select {
		case now := <-seen:
			return now
		case <-time.After(bootTimeout):
			t.Fatalf("the window never started the new build\n%s", term.Snapshot())
			return time.Time{}
		}
	}
}

func awaitBuild(t *testing.T, term *tuitest.Terminal, bin string) {
	t.Helper()
	waitUntil(t, "the window never ran the new build", 40*time.Second, func() (bool, string) {
		if code, exited := term.ExitCode(); exited {
			t.Fatalf("ASSERTION: the window ended with code %d in place of running the new build\n%s", code, term.Snapshot())
		}
		pid := windowPID(t, term)
		return processExe(pid) == bin, fmt.Sprintf("pid %d runs %s\n%s", pid, processExe(pid), term.Snapshot())
	})
}

func staysOnBuild(t *testing.T, term *tuitest.Terminal, bin, while string, within time.Duration) {
	t.Helper()
	end := time.Now().Add(within)
	waitUntil(t, "the time to watch the window never passed", within+uiTimeout, func() (bool, string) {
		if exe := processExe(windowPID(t, term)); exe != bin {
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
// so each test here reads the binary and the command line of the process that
// draws, and checks that the first process of the terminal never ends. The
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
		from, at := tape.mark(), watchStart(t, term)
		upgradeTo(t, f.base, bin)
		awaitBuild(t, term, bin)
		reportGap(t, tape, at(), fmt.Sprintf("remote-%d", i+1))
		if cmd := processCommand(t, windowPID(t, term)); !strings.Contains(cmd, "--host=build") || !strings.HasSuffix(cmd, " far-work") {
			t.Errorf("ASSERTION: the new build was started with %q, want the same host and session", cmd)
		}
		waitUntil(t, "the window did not come back to the far session where it was", uiTimeout, func() (bool, string) {
			s := term.Screen()
			return railCurrentIs(s, "far-work") && firstLineNumber(s) == top, fmt.Sprintf("top line %d, want %d\n%s", firstLineNumber(s), top, term.Snapshot())
		})
		noFlash(t, tape, from)
		oneParent(t, term)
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

func oneParent(t *testing.T, term *tuitest.Terminal) {
	t.Helper()
	waitUntil(t, "the window has more than one waiting parent, or a dead child is left", uiTimeout, func() (bool, string) {
		kids := procsUnder(t, term.Pid())
		return strings.Contains(processCommand(t, term.Pid()), waitingParent) && len(kids) == 1 && !kids[0].dead &&
			!strings.Contains(kids[0].args, waitingParent) && len(procsUnder(t, kids[0].pid)) == 0, fmt.Sprintf("%+v", kids)
	})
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

	from, at := tape.mark(), watchStart(t, term)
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
	got := rawFile(t, term, base)
	want := typeDuring(t, term, 2*time.Second, func() error {
		out, err := handoffCLI(t, base, 90*time.Second, "daemon", "upgrade", "--binary", newer)
		if err != nil {
			err = fmt.Errorf("%w: %s", err, out)
		}
		return err
	})
	awaitBuild(t, term, newer)
	sameKeys(t, want, got)
}

// TestKeysOfTheSwapStayWithTheirPane moves the focus of the far session while
// the terminal is between the two builds, and types at that moment. The keys go
// to the pane that the person saw, not to the pane that has the focus then.
func TestKeysOfTheSwapStayWithTheirPane(t *testing.T) {
	requireReal(t, "live upgrade execs a new binary")
	newer := newerTuios(t)
	f := newSwapFleet(t, "")
	term := f.attach(t, "far-focus", &swapTape{})
	mine := rawFile(t, term, f.base)
	path := filepath.Join(f.base, "other")
	other := newCommandWindow(t, f.remote, "far-focus", "other", false, "sh", "-c", "stty raw -echo; exec cat > "+posixQuote(path))
	if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 2 }, uiTimeout); err != nil {
		t.Fatalf("the second pane is not on screen: %v\n%s", err, term.Snapshot())
	}
	for _, file := range []string{filepath.Join(f.base, "typed"), path} {
		waitUntil(t, "both readers must open empty files", uiTimeout, func() (bool, string) {
			info, err := os.Stat(file)
			return err == nil && info.Size() == 0, fmt.Sprintf("%s: %v", file, err)
		})
	}
	at := watchStart(t, term)
	release := filepath.Join(f.base, "typed-all")
	gate := `if [ -n "$TUIOS_HANDOVER" ]; then
   while [ ! -f ` + posixQuote(release) + ` ]; do sleep 0.02; done
 fi`
	upgradeTo(t, f.base, wrapTuios(t, newer, gate))
	at()
	mustCall(t, f.remote, "focus-window", map[string]any{"session": "far-focus", "window": other})
	const want = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVW"
	if err := term.Type(want); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(release, nil, 0600); err != nil {
		t.Fatal(err)
	}
	awaitBuild(t, term, newer)
	defer func() {
		got, err := os.ReadFile(path)
		if err != nil {
			t.Errorf("read the keys from the second pane: %v", err)
		} else if len(got) > 0 {
			t.Errorf("ASSERTION: keys for the first pane went to the second one: %q", got)
		}
	}()
	sameKeys(t, want, mine)
}

func rawFile(t *testing.T, term *tuitest.Terminal, dir string) func() string {
	t.Helper()
	path := filepath.Join(dir, "typed")
	runInShell(t, term, "stty raw -echo; echo RA\"\"W; cat > "+posixQuote(path), "RAW", shellTimeout)
	return func() string {
		got, _ := os.ReadFile(path)
		return string(got)
	}
}

func typeDuring(t *testing.T, term *tuitest.Terminal, after time.Duration, work func() error) string {
	t.Helper()
	done := make(chan error, 1)
	go func() {
		err := errors.New("the update did not end")
		defer func() { done <- err }()
		err = work()
	}()
	var typed strings.Builder
	var ended time.Time
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for i := 0; ended.IsZero() || time.Since(ended) < after; i++ {
		<-tick.C
		k := string(rune('a' + i%26))
		typed.WriteString(k)
		if err := term.SendKeys(k); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
			ended = time.Now()
		default:
		}
	}
	return typed.String()
}

func sameKeys(t *testing.T, want string, read func() string) {
	t.Helper()
	var got string
	waitUntil(t, "keys typed across the upgrade are lost or doubled", uiTimeout, func() (bool, string) {
		got = read()
		same := commonKeys(want, got)
		return got == want, fmt.Sprintf("%d of %d keys are lost and %d are doubled\nwant %s\ngot  %s", len(want)-same, len(want), len(got)-same, want, got)
	})
	t.Logf("%d keys typed, 0 lost, 0 doubled", len(want))
}

func commonStart(a, b string) int {
	n := 0
	for n < min(len(a), len(b)) && a[n] == b[n] {
		n++
	}
	return n
}

func commonKeys(a, b string) int {
	row := make([]int, len(b)+1)
	for i := range a {
		diag := 0
		for j := range b {
			up := row[j+1]
			if a[i] == b[j] {
				row[j+1] = diag + 1
			} else {
				row[j+1] = max(up, row[j])
			}
			diag = up
		}
	}
	return row[len(b)]
}

const slowTakeover = "[ -n \"$TUIOS_HANDOVER\" ] && sleep 1"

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
// start, one that cannot reach the host, and ones that end or hang before the
// first frame. The person keeps the window as it was, reads what happened, and
// every key typed in that time goes where it was typed.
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
	for _, tc := range []struct{ name, body string }{
		{"cannot reach the host", "sleep 1; for a; do shift; [ \"$a\" = --host=build ] && a=--host=gone; set -- \"$@\" \"$a\"; done"},
		{"ends before it opens", "sleep 1; echo SHELL-SAYS; echo SHELL-SAYS >&2; exit 17"},
		{"is killed before it opens", "sleep 1; kill -9 $$"},
		{"hangs before it opens", "sleep 1; exec sleep 120"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSwapFleet(t, "")
			tape := &swapTape{}
			term := f.attach(t, "far-stuck", tape)
			far := rawFile(t, term, f.base)
			own := processExe(term.Pid())
			at, from := watchStart(t, term), tape.mark()
			upgradeTo(t, f.base, wrapTuios(t, newer, "if [ -n \"$TUIOS_HANDOVER\" ]; then "+strings.Replace(tc.body, "echo SHELL-SAYS; ", "", 1)+"; fi"))
			at()
			want := typeDuring(t, term, time.Second, func() error {
				return term.WaitFor(func(s tuitest.Screen) bool { return strings.Contains(s.Text(), "did not open this window") }, 60*time.Second)
			})
			sameKeys(t, want, far)
			noFlash(t, tape, from)
			if bytes.Contains(tape.since(from), []byte("SHELL-SAYS")) {
				t.Error("ASSERTION: the error of the new build went to the terminal")
			}
			staysOnBuild(t, term, own, "although the new build is gone", time.Second)
			if kids := procsUnder(t, term.Pid()); len(kids) > 0 {
				t.Errorf("ASSERTION: the window has children left: %+v", kids)
			}
			if !railCurrentIs(term.Screen(), "far-stuck") {
				t.Errorf("ASSERTION: the window left its session\n%s", term.Snapshot())
			}
			saveSwapFrame(t, term, strings.ReplaceAll(tc.name, " ", "-"))
		})
	}
	t.Run("cannot save the window", func(t *testing.T) {
		f := newSwapFleet(t, "")
		term := f.attach(t, "far-full", &swapTape{}, "TMPDIR="+filepath.Join(f.base, "no-such-folder"))
		own := processExe(term.Pid())
		upgradeTo(t, f.base, newer)
		waitText(t, term, "what happened", newerVersion+" did not open this window.")
		staysOnBuild(t, term, own, "although its state cannot be saved", 2*time.Second)
		runInShell(t, term, "echo OLD-\"\"WORKS", "OLD-WORKS", shellTimeout)
	})
}

// TestTheShellComesBackCleanWhenTheWindowIsKilled kills the window that an
// upgrade opened, then the process that waits for it. Each time the shell reads
// lines and echoes them again, and the terminal has none of the modes left.
func TestTheShellComesBackCleanWhenTheWindowIsKilled(t *testing.T) {
	requireReal(t, "live upgrade execs a new binary")
	newer := newerTuios(t)
	for _, tc := range []struct {
		name, code string
		signal     syscall.Signal
		parent     bool
	}{
		{"window killed", "137", syscall.SIGKILL, false},
		{"window ended", "0", syscall.SIGTERM, false},
		{"parent killed", "137", syscall.SIGKILL, true},
		{"parent ended", "0", syscall.SIGTERM, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := t.TempDir()
			startHandoffDaemon(t, base)
			newCommandWindow(t, base, "e2e-kill", "shell", false, "sh")
			tape := &swapTape{}
			term := startIn(t, base, startOpts{args: []string{"attach", "e2e-kill"}, out: tape,
				wrap: []string{"/bin/sh", "-c", "stty sane; \"$0\" \"$@\"; echo SHELL-CODE-$?; sleep 1; stty -a; echo STTY-END; exec cat"}})
			if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 1 }, bootTimeout); err != nil {
				t.Fatalf("never attached: %v\n%s", err, term.Snapshot())
			}
			first := procsUnder(t, term.Pid())[0].pid
			upgradeTo(t, base, newer)
			waitUntil(t, "the window never ran the new build", 40*time.Second, func() (bool, string) {
				w := windowUnder(t, first)
				return w != first && processExe(w) == newer, term.Snapshot()
			})
			victim, from := windowUnder(t, first), tape.mark()
			if tc.parent {
				victim = first
			}
			if err := syscall.Kill(victim, tc.signal); err != nil {
				t.Fatal(err)
			}
			waitUntil(t, "the shell never came back", 20*time.Second, func() (bool, string) {
				return bytes.Contains(tape.since(from), []byte("STTY-END")), term.Snapshot()
			})
			out := string(tape.since(from))
			if !strings.Contains(out, "SHELL-CODE-"+tc.code) {
				t.Errorf("ASSERTION: the shell read another code, want %s\n%s", tc.code, term.Snapshot())
			}
			for _, off := range []string{"-icanon", "-echo ", "-isig", "-opost"} {
				if strings.Contains(out, off) {
					t.Errorf("ASSERTION: the shell has %s\n%s", off, term.Snapshot())
				}
			}
			for _, seq := range []string{"\x1b[?1049l", "\x1b[?1003l", "\x1b[<1u"} {
				if !strings.Contains(out, seq) {
					t.Errorf("ASSERTION: the terminal never got %q", seq)
				}
			}
			saveSwapFrame(t, term, strings.ReplaceAll(tc.name, " ", "-"))
		})
	}
}

// TestSwapInAWindowThatIsTooSmall makes the terminal smaller than tuios needs,
// and upgrades. The new build opens there too, and works once there is room.
func TestSwapInAWindowThatIsTooSmall(t *testing.T) {
	requireReal(t, "live upgrade execs a new binary")
	newer := newerTuios(t)
	base := t.TempDir()
	startHandoffDaemon(t, base)
	newCommandWindow(t, base, "e2e-small", "shell", false, "sh")
	term := startIn(t, base, startOpts{args: []string{"attach", "e2e-small"}})
	if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 1 }, bootTimeout); err != nil {
		t.Fatalf("never attached: %v\n%s", err, term.Snapshot())
	}
	if err := term.Resize(30, 10); err != nil {
		t.Fatal(err)
	}
	upgradeTo(t, base, newer)
	awaitBuild(t, term, newer)
	saveSwapFrame(t, term, "too-small")
	if err := term.Resize(100, 30); err != nil {
		t.Fatal(err)
	}
	windowManagementMode(t, term)
	enterTerminalMode(t, term)
	runInShell(t, term, "echo ROOM-\"\"AGAIN", "ROOM-AGAIN", shellTimeout)
}

// TestPasteOpenAcrossTheUpgradeStaysWhole sends a third of a paste, upgrades
// the daemon, and sends the rest with a pause of more than two seconds in it.
// The window keeps its build until the paste is whole, and the shell gets every
// byte of it.
func TestPasteOpenAcrossTheUpgradeStaysWhole(t *testing.T) {
	requireReal(t, "live upgrade execs a new binary")
	newer := newerTuios(t)
	base := t.TempDir()
	startHandoffDaemon(t, base)
	newCommandWindow(t, base, "e2e-paste", "shell", false, "sh")
	term := startIn(t, base, startOpts{args: []string{"attach", "e2e-paste"}})
	if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 1 }, bootTimeout); err != nil {
		t.Fatalf("never attached: %v\n%s", err, term.Snapshot())
	}
	windowManagementMode(t, term)
	enterTerminalMode(t, term)
	file := filepath.Join(base, "pasted")
	runInShell(t, term, "stty raw -echo; echo REA\"\"DY; cat > "+posixQuote(file), "READY", shellTimeout)
	const third = 1 << 15
	var text strings.Builder
	for i := range 3 * third / 8 {
		fmt.Fprintf(&text, "%07d\n", i)
	}
	block := func(i int) string { return text.String()[i*third : (i+1)*third] }
	if err := term.Type("\x1b[200~" + block(0)); err != nil {
		t.Fatal(err)
	}
	upgradeTo(t, base, newer)
	if err := term.Type(block(1)); err != nil {
		t.Fatal(err)
	}
	staysOnBuild(t, term, tuiosBin, "with a paste open", 3*time.Second)
	if err := term.Type(block(2) + "\x1b[201~"); err != nil {
		t.Fatal(err)
	}
	want := strings.ReplaceAll(text.String(), "\n", "\r")
	waitUntil(t, "the paste is not whole", uiTimeout, func() (bool, string) {
		got, _ := os.ReadFile(file)
		same := commonStart(strings.ReplaceAll(string(got), "\n", "\r"), want)
		return same == len(want) && len(got) == same, fmt.Sprintf("%d bytes, want %d: they differ from byte %d: %.40q", len(got), len(want), same, got[same:])
	})
	awaitBuild(t, term, newer)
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
