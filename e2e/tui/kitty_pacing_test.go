package tuie2e

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

type frameHost struct {
	mu      sync.Mutex
	tail    []byte
	frames  int
	deletes int
	probe   chan struct{}
}

func newFrameHost() *frameHost { return &frameHost{probe: make(chan struct{}, 1)} }

var hostKeyRE = regexp.MustCompile(`(?:^|,)([a-zA-Z])=([^,]*)`)

func (h *frameHost) Write(p []byte) (int, error) {
	if bytes.Contains(p, []byte(da1Query)) {
		select {
		case h.probe <- struct{}{}:
		default:
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	data := append(h.tail, p...)
	h.tail = nil
	pos := 0
	for {
		k := bytes.Index(data[pos:], []byte("\x1b_G"))
		if k < 0 {
			h.tail = append([]byte(nil), data[max(pos, len(data)-2):]...)
			break
		}
		start := pos + k
		e := bytes.IndexAny(data[start+3:], ";\x1b")
		if e < 0 {
			if len(data)-start < 4096 {
				h.tail = append([]byte(nil), data[start:]...)
			}
			break
		}
		keys := map[string]string{}
		for _, m := range hostKeyRE.FindAllStringSubmatch(string(data[start+3:start+3+e]), -1) {
			keys[m[1]] = m[2]
		}
		if id, _ := strconv.Atoi(keys["i"]); id != 0 {
			switch keys["a"] {
			case "t":
				if s, _ := strconv.Atoi(keys["s"]); s > 0 {
					h.frames++
				}
			case "d":
				h.deletes++
			}
		}
		pos = start + 3 + e
	}
	return len(p), nil
}

func (h *frameHost) counts() (frames, deletes int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.frames, h.deletes
}

type pacingClient struct {
	term *tuitest.Terminal
	host *frameHost
}

const pacingCols, pacingRows = 100, 30

func attachPacingClient(t *testing.T, base, session string) *pacingClient {
	t.Helper()
	host := newFrameHost()
	term := startIn(t, base, startOpts{
		cols: pacingCols, rows: pacingRows,
		args: []string{"attach", session},
		env:  []string{"TUIOS_SIXEL_GRAPHICS=0"},
		out:  host,
	})
	answerKittyProbe(t, term, host.probe, pacingCols, pacingRows)
	if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 1 }, bootTimeout); err != nil {
		t.Fatalf("the client never attached: %v\n%s", err, term.Snapshot())
	}
	return &pacingClient{term: term, host: host}
}

func (c *pacingClient) stop(t *testing.T) {
	t.Helper()
	if err := syscall.Kill(c.term.Pid(), syscall.SIGSTOP); err != nil {
		t.Fatalf("stop the client: %v", err)
	}
}

func (c *pacingClient) resume() { _ = syscall.Kill(c.term.Pid(), syscall.SIGCONT) }

func startPacedGuest(t *testing.T, transport string) (base string, first *pacingClient, count string) {
	t.Helper()
	base = t.TempDir()
	killDaemon(t, base)
	if out, err := tuiosCLI(t, base, "new", "pacing", "--detach"); err != nil {
		t.Fatalf("create the session: %v: %s", err, out)
	}
	first = attachPacingClient(t, base, "pacing")
	runInShell(t, first.term, "echo PACE\"\"PANE", "PACEPANE", shellTimeout)

	bin := buildFrameloop(t)
	dir := t.TempDir()
	geom, count := filepath.Join(dir, "geom"), filepath.Join(dir, "count")
	typeLine(t, first.term, fmt.Sprintf("%s %s 60 0 %s %s", bin, geom, transport, count))
	deadline := time.Now().Add(shellTimeout)
	for guestFrames(count) < 5 {
		if time.Now().After(deadline) {
			t.Fatalf("the guest never wrote a frame\n%s", first.term.Snapshot())
		}
		time.Sleep(50 * time.Millisecond)
	}
	if s := announcedSizes(geom); len(s) > 0 && transport != "text" {
		t.Logf("pane %dx%d cells, %dx%d px, about %d KB a frame as base64",
			s[0][0], s[0][1], s[0][2], s[0][3], s[0][2]*s[0][3]*4*4/3/1024)
	}
	return base, first, count
}

func guestFrames(count string) int {
	for range 100 {
		b, err := os.ReadFile(count)
		if err != nil {
			return 0
		}
		if n, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil {
			return n
		}
		time.Sleep(time.Millisecond)
	}
	return 0
}

func rate(count string, d time.Duration, clients ...*pacingClient) (guest int, got []int) {
	g0 := guestFrames(count)
	before := make([]int, len(clients))
	for i, c := range clients {
		before[i], _ = c.host.counts()
	}
	time.Sleep(d)
	got = make([]int, len(clients))
	for i, c := range clients {
		f, _ := c.host.counts()
		got[i] = f - before[i]
	}
	return guestFrames(count) - g0, got
}

type cpuUse struct{ ran, waited time.Duration }

func (u cpuUse) sub(v cpuUse) cpuUse { return cpuUse{u.ran - v.ran, u.waited - v.waited} }

func (u cpuUse) String() string {
	return fmt.Sprintf("ran %s and waited %s for a CPU", u.ran.Round(time.Millisecond), u.waited.Round(time.Millisecond))
}

func schedOf(pid int) cpuUse {
	var u cpuUse
	if pid <= 0 {
		return u
	}
	dir := fmt.Sprintf("/proc/%d/task", pid)
	tasks, _ := os.ReadDir(dir)
	for _, task := range tasks {
		b, err := os.ReadFile(filepath.Join(dir, task.Name(), "schedstat"))
		if err != nil {
			continue
		}
		f := strings.Fields(string(b))
		if len(f) < 2 {
			continue
		}
		ran, _ := strconv.ParseInt(f[0], 10, 64)
		waited, _ := strconv.ParseInt(f[1], 10, 64)
		u.ran += time.Duration(ran)
		u.waited += time.Duration(waited)
	}
	return u
}

func guestPid(count string) int {
	ents, _ := os.ReadDir("/proc")
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		b, err := os.ReadFile("/proc/" + e.Name() + "/cmdline")
		if err != nil {
			continue
		}
		if args := bytes.Split(bytes.TrimRight(b, "\x00"), []byte{0}); len(args) > 1 && string(args[len(args)-1]) == count {
			return pid
		}
	}
	return 0
}

func daemonPid(base string) int {
	b, err := os.ReadFile(filepath.Join(base, "XDG_RUNTIME_DIR", "tuios", "tuios.sock.pid"))
	if err != nil {
		return 0
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	return pid
}

type starvedRun struct {
	guest, daemon int
	g, d          cpuUse
}

func watchCPU(guest, daemon int) *starvedRun {
	return &starvedRun{guest: guest, daemon: daemon, g: schedOf(guest), d: schedOf(daemon)}
}

const starvedRatio = 5

func (s *starvedRun) window() (starved bool, why string) {
	g, dm := schedOf(s.guest), schedOf(s.daemon)
	gw, dw := g.sub(s.g), dm.sub(s.d)
	s.g, s.d = g, dm
	why = fmt.Sprintf("the guest %s, the daemon %s", gw, dw)
	return gw.waited > starvedRatio*gw.ran || dw.waited > starvedRatio*dw.ran, why
}

type pacingTotals struct {
	held, skipped, cut int
	heldFor            time.Duration
}

var pacingLineRE = regexp.MustCompile(`held (\d+) times for (\S+), .* (\d+) frames skipped, (\d+) streams cut`)

func sumPacing(lines []string) pacingTotals {
	var p pacingTotals
	for _, l := range lines {
		if m := pacingLineRE.FindStringSubmatch(l); m != nil {
			h, _ := strconv.Atoi(m[1])
			d, _ := time.ParseDuration(m[2])
			s, _ := strconv.Atoi(m[3])
			c, _ := strconv.Atoi(m[4])
			p.held, p.skipped, p.cut = p.held+h, p.skipped+s, p.cut+c
			p.heldFor += d
		}
	}
	return p
}

func pacingLog(t *testing.T, base string) []string {
	t.Helper()
	out, err := tuiosCLI(t, base, "logs", "--all")
	if err != nil {
		t.Fatalf("tuios logs: %v: %s", err, out)
	}
	var lines []string
	for l := range strings.SplitSeq(out, "\n") {
		if strings.Contains(l, "output pacing") {
			lines = append(lines, strings.TrimSpace(l))
		}
	}
	return lines
}

// TestKittyStuckClientDoesNotSlowTheOthers: two clients on one graphics pane,
// and one of them stops reading. The guest and the other client keep their
// rate. The stopped client skips the frames it missed, and when it reads again
// it gets whole frames: no image data printed as text, and no image deleted.
//
// The rates while one client is stopped are held to the lowest rate of the
// three windows around the stop: the reading client alone, both clients
// reading before the stop, and both reading after it. The daemon holds the
// guest only while every client is behind, so with two clients reading the
// guest goes at the pace of the faster one. When the faster one is the client
// that stops, the guest falls to the pace of the slower one, which is the
// right pace and not a hold by the stopped client. On a busy runner the guest
// went from 26 frames to 15 that way, with the reading client taking 14 of
// them.
//
// The rate is bound by the CPU, and the load of a shared runner moves within
// seconds. A baseline from the window alone, 6 s before the stop, failed when
// the load rose in between: the rate fell from 64 frames alone to 32 with both
// reading, before any stop, and stayed at 30 with one stopped. A stopped client
// that sets the pace lowers only the stopped window, so the bracket still
// catches it.
//
// A machine short of memory stalls the guest itself for seconds: the daemon
// waits on the PTY with nothing to read, and no client is held. The stop is
// measured again, up to stopAttempts times, with the window after one attempt
// as the window before the next. A stopped client that sets the pace fails
// every attempt.
//
// A runner short of CPU starves the guest the same way. On CI the guest wrote
// 45 frames alone, 4 with one client stopped and 1 after the resume, and both
// clients got every frame it wrote. On one core the guest ran for 60 ms of a
// 3.6 s window and the daemon waited on an empty PTY for most of it. So each
// window reads from schedstat how long every thread of the guest and of the
// daemon ran and waited for a CPU. A window in which either waited over
// starvedRatio times as long as it ran is starved: on a loaded four-core box
// the ratio stays under 3, and a guest held in write() sleeps instead of
// waiting. When the last attempt fails in a starved window, the test skips
// with the numbers instead of a verdict.
//
// The window after the resume is also held to the windows before the first
// stop. As a bracket for the stopped window only, a guest still held after the
// resume lowered the bracket and hid itself, and a retry that starts from it
// hid it again. The stopped client must get most of what the guest writes
// after the resume, not a fixed count.
func TestKittyStuckClientDoesNotSlowTheOthers(t *testing.T) {
	requireReal(t, "asserts on OS processes (pids, signals, /proc)")
	base, fast, count := startPacedGuest(t, "b64")
	const window = 3 * time.Second
	guestAlone, gotAlone := rate(count, window, fast)
	t.Logf("one reading:  guest wrote %d frames, the client got %d in %s", guestAlone, gotAlone[0], window)

	stuck := attachPacingClient(t, base, "pacing")
	t.Cleanup(stuck.resume)
	deadline := time.Now().Add(shellTimeout)
	for f, _ := stuck.host.counts(); f < 5; f, _ = stuck.host.counts() {
		if time.Now().After(deadline) {
			t.Fatalf("the second client never got a frame\n%s", stuck.term.Snapshot())
		}
		time.Sleep(50 * time.Millisecond)
	}

	guestBoth, gotBoth := rate(count, window, fast, stuck)
	t.Logf("both reading: guest wrote %d frames, the clients got %v in %s", guestBoth, gotBoth, window)

	_, deletesBefore := stuck.host.counts()
	if garbage := base64Rows(stuck.term.Screen().Text()); len(garbage) > 0 {
		t.Errorf("image data was printed into the second client's pane as text before any stop:\n%s", strings.Join(garbage, "\n"))
	}
	if gotAlone[0] < 6 || gotBoth[0] < 6 {
		t.Fatalf("the reading client got only %d frames alone and %d with the other in %s before the stop; the stream is not running",
			gotAlone[0], gotBoth[0], window)
	}
	guestBefore, gotBefore := guestBoth, gotBoth[0]
	gpid, dpid := guestPid(count), daemonPid(base)
	if gpid == 0 || dpid == 0 {
		t.Fatalf("no pid for the guest (%d) or the daemon (%d)", gpid, dpid)
	}
	cpu := watchCPU(gpid, dpid)
	var gotAfter []int
	var failures []string
	var starved bool
	for attempt := 1; attempt <= stopAttempts; attempt++ {
		cpu.window()
		stuck.stop(t)
		guestStuck, gotStuck := rate(count, window, fast)
		stuck.resume()
		starvedStuck, whyStuck := cpu.window()
		t.Logf("one stopped:  guest wrote %d frames, the reading client got %d in %s; %s", guestStuck, gotStuck[0], window, whyStuck)
		var guestAfter int
		guestAfter, gotAfter = rate(count, window, stuck, fast)
		starvedAfter, whyAfter := cpu.window()
		t.Logf("resumed:      guest wrote %d frames, the stopped client got %d and the other %d in %s; %s",
			guestAfter, gotAfter[0], gotAfter[1], window, whyAfter)
		starved = starvedStuck || starvedAfter
		failures = failures[:0]
		if around := min(gotAlone[0], gotBefore, gotAfter[1]); gotStuck[0]*10 < around*6 {
			failures = append(failures, fmt.Sprintf("the reading client got %d frames while the other was stopped, %d in the windows around it (alone %d, before %d, after %d): the stopped client set the pace",
				gotStuck[0], around, gotAlone[0], gotBefore, gotAfter[1]))
		}
		if around := min(guestAlone, guestBefore, guestAfter); guestStuck*10 < around*6 {
			failures = append(failures, fmt.Sprintf("the guest wrote %d frames while a client was stopped, %d in the windows around it (alone %d, before %d, after %d): the stopped client held the guest",
				guestStuck, around, guestAlone, guestBefore, guestAfter))
		}
		if before := min(guestAlone, guestBoth); guestAfter*10 < before*6 {
			failures = append(failures, fmt.Sprintf("the guest wrote %d frames after the stopped client read again, %d before the first stop (alone %d, both %d): the pane was still held",
				guestAfter, before, guestAlone, guestBoth))
		}
		if gotAfter[0]*10 < guestAfter*6 {
			failures = append(failures, fmt.Sprintf("the stopped client got %d of the %d frames the guest wrote after it read again",
				gotAfter[0], guestAfter))
		}
		if len(failures) == 0 {
			break
		}
		if starved {
			t.Logf("attempt %d of %d: the runner starved the stream, so the windows prove nothing: %s", attempt, stopAttempts, strings.Join(failures, "; "))
		} else {
			t.Logf("attempt %d of %d: %s", attempt, stopAttempts, strings.Join(failures, "; "))
		}
		guestBefore, gotBefore = guestAfter, gotAfter[1]
	}

	_, deletes := stuck.host.counts()
	garbage := base64Rows(stuck.term.Screen().Text())
	t.Logf("resumed:      the stopped client got %d frames in its last %s, %d deletes, %d rows of base64",
		gotAfter[0], window, deletes-deletesBefore, len(garbage))
	log := pacingLog(t, base)
	t.Logf("daemon: %s", strings.Join(log, "\n  "))
	totals := sumPacing(log)

	if totals.cut > 0 {
		t.Errorf("the daemon cut %d client streams: the stopped client fell behind instead of skipping frames", totals.cut)
	}
	if totals.skipped == 0 {
		t.Errorf("the stopped client skipped no frames")
	}
	if deletes > deletesBefore {
		t.Errorf("the stopped client's image was deleted %d times: its stream was cut", deletes-deletesBefore)
	}
	if len(garbage) > 0 {
		t.Errorf("image data was printed into the stopped client's pane as text:\n%s", strings.Join(garbage, "\n"))
	}
	if len(failures) > 0 && starved && !t.Failed() {
		t.Skipf("the runner starved the guest or the daemon of CPU in the last attempt, so the rates prove nothing: %s", strings.Join(failures, "; "))
	}
	for _, f := range failures {
		t.Error(f)
	}
}

// TestKittySlowClientHoldsTheGuest: the only client reads in bursts, stopped
// for 150 ms out of every 200. Every client is behind, so the daemon holds the
// guest in write() instead of reading frames nobody can take.
//
// The test reads the time the daemon held the pane, and not the guest's rate.
// The rate is bound by the CPU. On a busy runner the guest wrote 29 frames in the
// burst window and 25 in the window before it, with the pane held for 1.2 s,
// because the guest was slower in the first window for reasons of its own.
//
// The time held is bound by the machine too. A hold only happens while the guest
// is writing, so a guest short of CPU is held for less than the 2.25 s the client
// is stopped: 851 ms was seen. So the floor is what tells a held pane from one
// that is not: a pane that is not held is held for none of it, and this is well
// under the least seen and well over the 123 ms of a reading client.
func TestKittySlowClientHoldsTheGuest(t *testing.T) {
	requireReal(t, "asserts on OS processes (pids, signals, /proc)")
	base, client, count := startPacedGuest(t, "b64")

	const window = 3 * time.Second
	guestFree, gotFree := rate(count, window, client)
	t.Logf("reading:       guest wrote %d frames, the client got %d in %s", guestFree, gotFree[0], window)
	before := sumPacing(pacingLog(t, base))

	done := make(chan struct{})
	go dutyCycle(client, 150*time.Millisecond, 50*time.Millisecond, done)
	guestSlow, gotSlow := rate(count, window, client)
	close(done)
	t.Logf("in bursts:     guest wrote %d frames, the client got %d in %s", guestSlow, gotSlow[0], window)
	time.Sleep(pacingReportWait)
	log := pacingLog(t, base)
	t.Logf("daemon: %s", strings.Join(log, "\n  "))
	after := sumPacing(log)
	heldFor := after.heldFor - before.heldFor
	t.Logf("held for %s of the %s in bursts", heldFor, window)

	if guestFree < 6 {
		t.Fatalf("the guest wrote only %d frames in %s with the client reading", guestFree, window)
	}
	if heldFor < window/10 {
		t.Errorf("the daemon held the guest for %s of %s while its only client read in bursts: the pane was not held",
			heldFor, window)
	}
	if garbage := base64Rows(client.term.Screen().Text()); len(garbage) > 0 {
		t.Errorf("image data was printed into the pane as text:\n%s", strings.Join(garbage, "\n"))
	}
}

const pacingReportWait = 2500 * time.Millisecond

const stopAttempts = 3

// TestTextFloodPaneIsNeverHeld: the same client in bursts, on a pane that
// floods text and draws no graphics. A text pane is read as before: the guest
// is never held, whatever its clients do.
func TestTextFloodPaneIsNeverHeld(t *testing.T) {
	requireReal(t, "asserts on OS processes (pids, signals, /proc)")
	base, client, count := startPacedGuest(t, "text")

	const window = 3 * time.Second
	guestFree, _ := rate(count, window)
	done := make(chan struct{})
	go dutyCycle(client, 900*time.Millisecond, 100*time.Millisecond, done)
	guestSlow, _ := rate(count, window)
	close(done)
	log := pacingLog(t, base)
	t.Logf("text guest wrote %d frames in %s with the client reading, %d with it in bursts", guestFree, window, guestSlow)
	t.Logf("daemon: %s", strings.Join(log, "\n  "))

	if guestFree < 100 {
		t.Fatalf("the text guest wrote only %d frames in %s", guestFree, window)
	}
	if held := sumPacing(log).held; held > 0 {
		t.Errorf("the daemon held a pane that draws no graphics %d times:\n  %s", held, strings.Join(log, "\n  "))
	}
}

func dutyCycle(c *pacingClient, stopped, running time.Duration, done <-chan struct{}) {
	defer c.resume()
	for {
		_ = syscall.Kill(c.term.Pid(), syscall.SIGSTOP)
		select {
		case <-done:
			return
		case <-time.After(stopped):
		}
		c.resume()
		select {
		case <-done:
			return
		case <-time.After(running):
		}
	}
}

// TestKittyAttachDuringAStreamPrintsNoImageData: a client that attaches while
// a pane streams frames starts its stream wherever the pane has got to, which
// is usually inside a frame. The daemon starts it after that frame. Starting
// inside one handed the client the rest of an image with no start, and the
// client printed the image data into the pane as text. A gapped stream resumes
// the same way. Each attach lands at a new point in the stream.
func TestKittyAttachDuringAStreamPrintsNoImageData(t *testing.T) {
	requireReal(t, "asserts on OS processes (pids, signals, /proc)")
	base, _, count := startPacedGuest(t, "b64")
	const attaches = 16
	for i := range attaches {
		c := attachPacingClient(t, base, "pacing")
		deadline := time.Now().Add(shellTimeout)
		for f, _ := c.host.counts(); f < 3; f, _ = c.host.counts() {
			if time.Now().After(deadline) {
				t.Fatalf("attach %d never got a frame; the guest has written %d\n%s\ndaemon:\n  %s",
					i+1, guestFrames(count), c.term.Snapshot(), strings.Join(pacingLog(t, base), "\n  "))
			}
			time.Sleep(50 * time.Millisecond)
		}
		if garbage := base64Rows(c.term.Screen().Text()); len(garbage) > 0 {
			t.Fatalf("attach %d of %d printed image data into the pane as text:\n%s",
				i+1, attaches, strings.Join(garbage, "\n"))
		}
		_ = c.term.Close()
	}
}

var base64Run = regexp.MustCompile(`[A-Za-z0-9+/]{48,}`)

func base64Rows(screen string) []string {
	var out []string
	for line := range strings.SplitSeq(screen, "\n") {
		if base64Run.MatchString(line) {
			out = append(out, fmt.Sprintf("  %.100s", line))
			if len(out) == 5 {
				break
			}
		}
	}
	return out
}
