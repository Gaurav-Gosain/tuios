package tuie2e

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestDnDOverlayFollowsAFastDrag drives a drag from the terminal's side of
// the desktop bridge at about 1000 moves a second, the rate a fast hand gives
// on a high-rate mouse, and measures how long each move takes to show on the
// client's screen: the drag label must stand at the newest position and never
// trail behind through a queue of old ones.
//
// The main check is the number of frames the client composes during the
// burst, read from its counters with SIGUSR1. The motion budget allows one
// frame per frame period, whatever the moves. A client that composes a frame
// for each move, or for each answer to the terminal, composes hundreds to
// thousands more. That count does not depend on the load of the runner.
//
// The latency is reported, and its p95 only has a wide ceiling. On a shared
// runner it is a sample of the load: in CI it reached 52 ms with a fixed
// client, and on two cores shared with a busy neighbour it reached 700 ms. A
// fixed p95 of 50 ms failed there about one run in three. The ceiling still
// catches a label that waits in the draw path, which composes few frames.
//
// The counter probes before the burst check that the client can get CPU
// time. A thread waiting in a write or on a timer does not wait in the run
// queue. Once the first timed move goes out, every wait counts.
//
// How this could pass wrongly, written down first:
//   - the label could be found at a stale spot that happens to match a later
//     move. Every move goes to its own cell, so a label position names exactly
//     one move.
//   - the moves could arrive slower than intended, which hides a backlog and
//     composes fewer frames. The test records the send times and fails when
//     the burst ran under 500 a second. A client that falls behind stops
//     reading its input, which slows the sender too.
//   - the last move alone could be measured. Every move is measured: a move is
//     shown by the first frame that shows it or any later move.
//   - the frame limit could grow with a slow client. It grows with the time
//     from the first count to the last, and a client that composes a frame per
//     move composes more frames than that time allows.
//
// Negative control: on main before the fix, every move composed a whole
// frame and the label fell seconds behind. See NEGATIVE_CONTROLS.md.
func TestDnDOverlayFollowsAFastDrag(t *testing.T) {
	requireReal(t, "the emulated terminal side of the bridge")
	term, base, session, left, right := dndBigBoard(t)
	for _, p := range []winRect{left, right} {
		runInPane(t, base, session, p, busyPane, "BUSYREADY")
	}
	waitHostWrote(t, term, osc72("t=q"), "the probe")
	if err := term.Type(osc72("t=q")); err != nil {
		t.Fatal(err)
	}
	waitHostWrote(t, term, "\x1b]72;t=o:x=1", "the registration")

	cols := left.Width - 4
	rows := left.Height - 4
	at := func(i int) (int, int) { return left.X + 1 + i%cols, left.Y + 1 + (i/cols)%rows }
	move := func(i int) string {
		x, y := at(i)
		return osc72(fmt.Sprintf("t=m:x=%d:y=%d:X=%d:Y=%d:o=1;text/uri-list", x, y, x*8, y*16))
	}
	const marker = "files from the desktop"
	find := func(s tuitest.Screen) (int, int, bool) {
		_, h := s.Size()
		for r := 0; r < h; r++ {
			if c := strings.Index(s.Line(r), marker); c >= 0 {
				return len([]rune(s.Line(r)[:c])), r, true
			}
		}
		return 0, 0, false
	}

	if err := term.Type(move(0)); err != nil {
		t.Fatal(err)
	}
	var dc, dr int
	if err := term.WaitForDesc("the drag label after the first move", func(s tuitest.Screen) bool {
		c, r, ok := find(s)
		if ok {
			x, y := at(0)
			dc, dr = c-x, r-y
		}
		return ok
	}, uiTimeout); err != nil {
		t.Fatal(err)
	}

	n := 2000
	if v := os.Getenv("TUIOS_E2E_DND_MOVES"); v != "" {
		fmt.Sscan(v, &n)
	}
	n = min(n, cols*rows)
	index := map[[2]int]int{}
	for i := 1; i <= n; i++ {
		x, y := at(i)
		index[[2]int{x + dc, y + dr}] = i
	}

	pid := term.Pid()
	stats := filepath.Join(base, "tickstats")
	var f0 uint64
	before := schedOf(pid)
	ready := 0
	waitUntil(t, "the client cannot get CPU time before the drag", uiTimeout, func() (bool, string) {
		f0 = sampleIdle(t, pid, stats).stats["composed"]
		now := schedOf(pid)
		use := now.sub(before)
		before = now
		if use.waited > starvedRatio*use.ran {
			ready = 0
		} else {
			ready++
		}
		return ready >= 3, use.String()
	})

	sent := make([]time.Time, n+1)
	var mu sync.Mutex
	type seen struct {
		at time.Time
		i  int
	}
	var shown []seen
	done := make(chan error, 1)
	go func() {
		done <- term.WaitForDesc("the label at the last move", func(s tuitest.Screen) bool {
			now := time.Now()
			_, h := s.Size()
			best := -1
			for r := 0; r < h; r++ {
				line := s.Line(r)
				if c := strings.Index(line, marker); c >= 0 {
					if i, ok := index[[2]int{len([]rune(line[:c])), r}]; ok && i > best {
						best = i
					}
				}
			}
			if best > 0 {
				mu.Lock()
				shown = append(shown, seen{now, best})
				mu.Unlock()
			}
			return best == n
		}, 60*time.Second)
	}()

	t0 := time.Now()
	c0 := cpuTicks(pid)
	pace := time.NewTicker(time.Millisecond)
	defer pace.Stop()
	start := time.Now()
	for i := 1; i <= n; i++ {
		for time.Now().Before(start.Add(time.Duration(i) * time.Millisecond)) {
			<-pace.C
		}
		sent[i] = time.Now()
		if err := term.Type(move(i)); err != nil {
			t.Fatal(err)
		}
	}
	sendTook := time.Since(start)
	err := <-done
	cpu := time.Duration(cpuTicks(pid)-c0) * 10 * time.Millisecond
	var composed uint64
	if err == nil {
		composed = sampleIdle(t, pid, stats).stats["composed"] - f0
	}
	window := time.Since(t0)
	use := schedOf(pid).sub(before)
	t.Logf("During the drag the client %s.", use)
	frameLimit := uint64(window/dndFramePeriod)*3/2 + 10
	rate := float64(n) / sendTook.Seconds()

	mu.Lock()
	defer mu.Unlock()
	lat := make([]time.Duration, 0, n)
	k := 0
	for i := 1; i <= n; i++ {
		for k < len(shown) && shown[k].i < i {
			k++
		}
		if k == len(shown) {
			lat = append(lat, time.Since(sent[i]))
			continue
		}
		lat = append(lat, shown[k].at.Sub(sent[i]))
	}
	slices.Sort(lat)
	p50, p95, worst := lat[len(lat)/2], lat[len(lat)*95/100], lat[len(lat)-1]
	report := fmt.Sprintf("moves=%d rate=%.0f/s sent_in=%s frames_seen=%d composed=%d p50=%s p95=%s max=%s cpu=%s\n",
		n, rate, sendTook.Round(time.Millisecond), len(shown), composed, p50.Round(100*time.Microsecond), p95.Round(100*time.Microsecond), worst.Round(100*time.Microsecond), cpu)
	t.Log(report)
	dir := artifactDir(t)
	_ = os.WriteFile(filepath.Join(dir, "latency.txt"), []byte(report), 0o644)
	saveArtifact(t, term, dir, "after-the-drag")
	if err != nil {
		t.Fatalf("the label never reached the last move: %v", err)
	}
	if rate < 500 {
		t.Errorf("the moves went out at %.0f a second, want at least 500: the client stopped reading its input", rate)
	}
	if composed > frameLimit {
		t.Errorf("the client composed %d frames for %d moves in %s, want at most %d: it draws a frame for each move", composed, n, window.Round(time.Millisecond), frameLimit)
	}
	if p95 > dndLagCeiling && use.waited > starvedRatio*use.ran {
		t.Skipf("the runner starved the client of CPU, so the lag proves nothing: the client %s, and the label trailed by %s", use, p95)
	}
	if p95 > dndLagCeiling {
		t.Errorf("the drag label trails the pointer: p95 %s from a move to the frame that shows it, want at most %s (p50 %s, max %s)", p95, dndLagCeiling, p50, worst)
	}
}

const (
	dndFramePeriod = time.Second / 60
	dndLagCeiling  = 500 * time.Millisecond
)

const busyPane = "for i in $(seq 1 120); do printf '\\033[3%dm%03d %s\\033[0m\\n' $((i % 7 + 1)) $i 'the quick brown fox jumps over the lazy dog, the quick brown fox jumps over the lazy dog, again and again'; done; echo BUSY''READY"

func dndBigBoard(t *testing.T) (term *tuitest.Terminal, base, session string, left, right winRect) {
	t.Helper()
	session = "e2e-dnd"
	base = t.TempDir()
	writeConfig(t, base, deskConfig)
	out := &lockedBuffer{}
	term = startIn(t, base, startOpts{cols: 300, rows: 80, args: []string{"new", session}, env: []string{"TUIOS_CELL_SIZE=8x16", "TUIOS_STATS_FILE=" + filepath.Join(base, "tickstats")}, out: out})
	dndHostOut.Store(term, out)
	killDaemon(t, base)
	waitBoot(t, term)
	newWindow(t, term)
	newWindow(t, term)
	waitWindowCount(t, term, 2, "dnd board setup")
	rects := waitForSettledGeometryIn(t, base, session, 2)
	left, right = rects[0], rects[1]
	if right.X < left.X {
		left, right = right, left
	}
	enterTerminalMode(t, term)
	return term, base, session, left, right
}
