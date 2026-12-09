package tuie2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
	"tuios.dev/shot"
)

// TestRailFileDragFollowsPointer measures how far the drag label of a files
// row trails the pointer, in both ways a row is carried. tuios carries it
// with the mouse reports of the terminal. The terminal carries it, with
// [panes] drag_and_drop_desktop on, once it starts its own drag, and then
// reports the pointer with drag moves (t=m). Each round sends the motion a
// fast hand makes: a burst of reports in one write, then a stream at one
// report every few milliseconds. The label must stand at the last pointer
// cell within a few frames of the last report, and must not trail the
// pointer by more than a few frames during the stream.
//
// The ways the label can trail the pointer, written down first:
//   - It is drawn only on a fixed tick or an animation timer, so it shows the
//     pointer of an older frame.
//   - Easing or a spring chases the pointer instead of jumping to it.
//   - Reports queue behind each other and each one pays for a whole frame,
//     so the screen falls further behind the faster the hand moves.
//   - A throttle on motion drops the last report, and the label stays at a
//     stale cell until the next one.
//   - A report moves the label but marks no frame due, so the label shows
//     the new cell only when something else draws.
//   - The position is read from a stale event, not from the latest report.
//
// The test reads the screen as a person sees it. The label cell is
// calibrated against a pointer at rest, so the test does not depend on the
// label layout. PERF lines report the latency, the trail and the client CPU.
//
// NEGATIVE CONTROL: see NEGATIVE_CONTROLS.md, "A rail file drag follows the
// pointer".
func TestRailFileDragFollowsPointer(t *testing.T) {
	const name = "follow-me.txt"
	fixture := func(t *testing.T) string {
		t.Helper()
		dir, err := os.MkdirTemp("/tmp", "dnd")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(dir) })
		if dir, err = filepath.EvalSymlinks(dir); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	cdHere := func(dir string) string {
		return "cd " + dir + " && printf '\\033]7;file://%s\\033\\\\%s\\n' \"$PWD\" lis\"\"ted"
	}

	t.Run("tuios carries the drag", func(t *testing.T) {
		dir := fixture(t)
		const cols, rows = 240, 50
		term, _ := start(t, startOpts{daemonDefault: true, cols: cols, rows: rows})
		waitBoot(t, term)
		newWindow(t, term)
		waitWindowCount(t, term, 1, "opening a shell for the listing")
		enterTerminalMode(t, term)
		runInShell(t, term, cdHere(dir), "listed", uiTimeout)
		leaveTerminalMode(t, term)
		toggleSidebarViaPalette(t, term)
		waitForAll(t, term, uiTimeout, "the listing", name)
		railCol, railRow, ok := findOnGrid(term.Screen(), name)
		if !ok {
			t.Fatalf("no row for %q:\n%s", name, term.Snapshot())
		}
		motion := func(x, y int) string {
			s, _ := tuitest.MouseEvent{Col: x, Row: y, Button: tuitest.MouseLeft, Action: tuitest.MouseDrag}.Encode()
			return s
		}
		mousePress(t, term, railCol, railRow, tuitest.MouseLeft, 0)
		area := dragArea{lo: cols / 3, hi: cols - 90, top: 4, bottom: rows - 8}
		if railCol > cols/2 {
			area.lo, area.hi = 10, cols/2
		}
		restX, restY := area.rest()
		for i := 1; i <= 4; i++ {
			mouseMotion(t, term, railCol+(restX-railCol)*i/4, railRow+(restY-railRow)*i/4, tuitest.MouseLeft, 0)
		}
		defer mouseRelease(t, term, restX, restY, tuitest.MouseLeft, 0)
		followPointer(t, term, followRig{name: name, railCol: railCol, railRow: railRow, area: area, report: motion, round: "tuios"})
	})

	t.Run("the terminal carries the drag", func(t *testing.T) {
		requireReal(t, "the emulated terminal side of the bridge")
		dir := fixture(t)
		term, base, session, left, right := dndBoardEnv(t, deskConfig, nil)
		for _, p := range []winRect{left, right} {
			runInPane(t, base, session, p, cdHere(dir), "listed")
		}
		if out, err := tuiosCLI(t, base, "run-command", "-s", session, "Action", "prefix_toggle_sidebar"); err != nil {
			t.Fatalf("open the rail: %v\n%s", err, out)
		}
		if err := term.WaitForText(name, uiTimeout); err != nil {
			t.Fatalf("the files section never listed %s: %v\n%s", name, err, term.Snapshot())
		}
		waitHostWrote(t, term, osc72("t=q"), "the probe")
		if err := term.Type(osc72("t=q")); err != nil {
			t.Fatal(err)
		}
		waitHostWrote(t, term, "\x1b]72;t=o:x=1", "the registration")
		railCol, railRow, ok := findOnGrid(term.Screen(), name)
		if !ok {
			t.Fatalf("no row for %s:\n%s", name, term.Snapshot())
		}
		mousePress(t, term, railCol, railRow, tuitest.MouseLeft, 0)
		for _, dx := range []int{2, 5, 8} {
			mouseMotion(t, term, railCol+dx, railRow, tuitest.MouseLeft, 0)
		}
		hx := railCol + 8
		if err := term.Type(osc72(fmt.Sprintf("t=o:x=%d:y=%d:X=%d:Y=%d", hx, railRow, hx*8, railRow*16))); err != nil {
			t.Fatal(err)
		}
		waitHostWrote(t, term, osc72("t=P:x=-1"), "the drag start")
		move := func(x, y int) string {
			return osc72(fmt.Sprintf("t=m:x=%d:y=%d:X=%d:Y=%d:o=1;text/uri-list text/plain", x, y, x*8, y*16))
		}
		if err := term.Type(osc72("t=E;OK")); err != nil {
			t.Fatal(err)
		}
		cols, rows := term.Screen().Size()
		area := dragArea{lo: cols / 3, hi: cols - 70, top: 4, bottom: rows - 8}
		if railCol > cols/2 {
			area.lo, area.hi = 6, cols/2-30
		}
		restX, restY := area.rest()
		for i := 1; i <= 4; i++ {
			if err := term.Type(move(hx+(restX-hx)*i/4, railRow+(restY-railRow)*i/4)); err != nil {
				t.Fatal(err)
			}
			pause(t, "space the moves as a hand does", mouseGap)
		}
		followPointer(t, term, followRig{name: name, railCol: railCol, railRow: railRow, area: area, report: move, round: "terminal"})
		if err := term.Type(osc72("t=m:x=-1:y=-1") + osc72("t=e:x=4:y=1")); err != nil {
			t.Fatal(err)
		}
	})
}

// TestHeldPaneDropZoneFollowsPointer carries pane C of a BSP board from its
// own slot onto the right edge of pane A in one move, and measures how long
// the drop zone takes to show on A. The highlight must show within a few
// frames of the move, so it keeps up with a pane carried across the screen.
//
// How this could pass wrongly, written down first:
//   - The held pane covers part of A after the move, and moving it changes
//     cells. Only cells of A outside the held pane, before and after, count.
//   - A change could come from something other than the highlight, such as a
//     focus change. The press is made and the screen settles before the
//     cells are read, and the pointer rests in C's own slot, where no zone
//     shows.
//
// NEGATIVE CONTROL: with appearance.drop_preview_delay at 120ms, the old
// default, the highlight shows after more than 120 ms. See
// NEGATIVE_CONTROLS.md, "A rail file drag follows the pointer".
func TestHeldPaneDropZoneFollowsPointer(t *testing.T) {
	term, _, p := dropBoardWith(t, "drop-follow", chromeDepths[2].env, "")
	if err := settleScreen(term, uiTimeout); err != nil {
		t.Fatalf("the screen never settled before the press: %v", err)
	}
	col := p.c.X + 10
	mousePress(t, term, col, p.c.Y, tuitest.MouseLeft, 0)
	for i := 1; i <= 4; i++ {
		mouseMotion(t, term, col, p.c.Y+i, tuitest.MouseLeft, 0)
	}
	defer mouseRelease(t, term, col, p.c.Y+4, tuitest.MouseLeft, 0)
	if err := settleScreen(term, uiTimeout); err != nil {
		t.Fatalf("the screen never settled with the pane held: %v", err)
	}
	art := artifactDir(t)
	saveArtifact(t, term, art, "1-held-in-its-slot")
	pre := readCells(term.Screen())

	x, y := p.a.X+p.a.Width-3, p.a.Y+p.a.Height/2
	held := winRect{X: x - (col - p.c.X), Y: y, Width: p.c.Width, Height: p.c.Height}
	changed := func(s tuitest.Screen) bool {
		now := readCells(s)
		for r := p.a.Y; r < p.a.Y+p.a.Height; r++ {
			for c := p.a.X; c < p.a.X+p.a.Width; c++ {
				if covers(held, c, r) {
					continue
				}
				a, b := pre[r][c], now[r][c]
				if a.Content != b.Content || a.Fg != b.Fg || a.Bg != b.Bg || a.Reverse != b.Reverse {
					return true
				}
			}
		}
		return false
	}
	t0 := time.Now()
	mouseMotionNoWait(t, term, x, y)
	var shown, moved time.Duration
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		if moved == 0 && cornerAt(s, held.X, held.Y) {
			moved = time.Since(t0)
		}
		if shown == 0 && changed(s) {
			shown = time.Since(t0)
		}
		return shown != 0 && moved != 0
	}, 5*time.Second); err != nil {
		saveArtifact(t, term, art, "2-no-zone")
		t.Fatalf("within 5s of the move the held pane moved after %v and the zone showed after %v:\n%s", moved, shown, term.Snapshot())
	}
	saveArtifact(t, term, art, "2-zone-shown")
	savePNG(t, term.Screen(), shot.XTermPalette(), art, "2-zone-shown")
	t.Logf("PERF drop-zone: the held pane moved after %.1f ms, the zone showed after %.1f ms", msOf(moved), msOf(shown))
	if limit := 4 * time.Second / 60; moved > limit {
		t.Errorf("the held pane reached the pointer %v after the move, over %v", moved, limit)
	}
	if limit := 4 * time.Second / 60; shown > limit {
		t.Errorf("the drop zone showed %v after the move, over %v", shown, limit)
	}
}

func mouseMotionNoWait(t *testing.T, term *tuitest.Terminal, x, y int) {
	t.Helper()
	if err := term.SendMouse(tuitest.MouseEvent{Col: x, Row: y, Button: tuitest.MouseLeft, Action: tuitest.MouseDrag}); err != nil {
		t.Fatalf("motion at (%d,%d): %v", x, y, err)
	}
}

type dragArea struct{ lo, hi, top, bottom int }

func (a dragArea) rest() (int, int) { return (a.lo + a.hi) / 2, (a.top + a.bottom) / 2 }

type followRig struct {
	name             string
	railCol, railRow int
	area             dragArea
	report           func(x, y int) string
	round            string
}

func followPointer(t *testing.T, term *tuitest.Terminal, rig followRig) {
	t.Helper()
	art := artifactDir(t)
	frame := func(shotName string) {
		t.Helper()
		saveArtifact(t, term, art, shotName)
		savePNG(t, term.Screen(), shot.XTermPalette(), art, shotName)
	}
	label := func(s tuitest.Screen) (int, int, bool) {
		w, h := s.Size()
		for r := range h {
			for c := range w {
				if (c != rig.railCol || r != rig.railRow) && gridMatchesAt(s, c, r, rig.name) {
					return c, r, true
				}
			}
		}
		return 0, 0, false
	}
	send := func(s string) {
		t.Helper()
		if err := term.Type(s); err != nil {
			t.Fatalf("send a report: %v", err)
		}
	}
	a := rig.area
	restX, restY := a.rest()

	var dx, dy int
	var steady time.Time
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		c, r, ok := label(s)
		if !ok || !strings.Contains(s.Text(), "(") {
			return false
		}
		if c-restX != dx || r-restY != dy {
			dx, dy, steady = c-restX, r-restY, time.Now()
		}
		return time.Since(steady) > time.Second
	}, uiTimeout); err != nil {
		frame("no-label")
		t.Fatalf("the drag label never named the pane: %v\n%s", err, term.Snapshot())
	}
	t.Logf("the label stands at the pointer + (%d,%d)", dx, dy)
	frame("at-rest")

	pointerOf := func(s tuitest.Screen) (int, int, bool) {
		c, r, ok := label(s)
		return c - dx, r - dy, ok
	}
	settle := func(x, y int, from time.Time) time.Duration {
		t.Helper()
		var at time.Time
		if err := term.WaitFor(func(s tuitest.Screen) bool {
			if px, py, ok := pointerOf(s); ok && px == x && py == y {
				at = time.Now()
				return true
			}
			return false
		}, time.Until(from.Add(5*time.Second))); err == nil {
			return at.Sub(from)
		}
		frame("stuck")
		px, py, _ := pointerOf(term.Screen())
		t.Errorf("the label never reached the pointer at (%d,%d) in 5s, it shows (%d,%d):\n%s", x, y, px, py, term.Snapshot())
		return 5 * time.Second
	}
	pid := term.Pid()
	period := time.Second / 60

	const burstN = 400
	var burst strings.Builder
	span := a.hi - a.lo
	var bx, by int
	for i := range burstN {
		bx, by = a.lo+(i*7)%span, a.top+(i*3)%(a.bottom-a.top)
		burst.WriteString(rig.report(bx, by))
	}
	c0 := cpuTicks(pid)
	t0 := time.Now()
	send(burst.String())
	burstLatency := settle(bx, by, t0)
	burstCPU := time.Duration(cpuTicks(pid)-c0) * 10 * time.Millisecond

	const gap = 4 * time.Millisecond
	const streamN = 300
	path := make([][2]int, streamN)
	for i := range path {
		x := a.lo + i%span
		if (i/span)%2 == 1 {
			x = a.hi - 1 - i%span
		}
		path[i] = [2]int{x, a.top + 2*(i/span)}
	}
	var trail []time.Duration
	sent := make([]time.Time, streamN)
	c0 = cpuTicks(pid)
	ts := time.Now()
	pace := time.NewTicker(gap)
	defer pace.Stop()
	for i, p := range path {
		sent[i] = time.Now()
		send(rig.report(p[0], p[1]))
		if px, py, ok := pointerOf(term.Screen()); ok {
			if j := slices.Index(path[:i+1], [2]int{px, py}); j >= 0 {
				trail = append(trail, time.Since(sent[j]))
			}
		}
		if i == streamN/2 {
			frame("mid-stream")
		}
		<-pace.C
	}
	last := path[streamN-1]
	streamLatency := settle(last[0], last[1], sent[streamN-1])
	streamSecs := time.Since(ts).Seconds()
	streamCPU := time.Duration(cpuTicks(pid)-c0) * 10 * time.Millisecond
	frame("settled")

	slices.Sort(trail)
	pct := func(p float64) time.Duration {
		if len(trail) == 0 {
			return 0
		}
		return trail[min(len(trail)-1, int(p*float64(len(trail))))]
	}
	report := map[string]any{
		"round":               rig.round,
		"burst_reports":       burstN,
		"burst_latency_ms":    msOf(burstLatency),
		"burst_cpu_ms":        msOf(burstCPU),
		"stream_reports":      streamN,
		"stream_gap_ms":       msOf(gap),
		"stream_latency_ms":   msOf(streamLatency),
		"stream_trail_p50_ms": msOf(pct(0.5)),
		"stream_trail_p90_ms": msOf(pct(0.9)),
		"stream_trail_max_ms": msOf(pct(1)),
		"stream_samples":      len(trail),
		"stream_cpu_ms_per_s": msOf(streamCPU) / streamSecs,
	}
	if b, err := json.MarshalIndent(report, "", "  "); err == nil {
		_ = os.WriteFile(filepath.Join(art, "follow.json"), b, 0o644)
	}
	t.Logf("PERF drag-follow/%s: burst of %d reports, the label at the last cell after %.1f ms, %.0f ms CPU",
		rig.round, burstN, msOf(burstLatency), msOf(burstCPU))
	t.Logf("PERF drag-follow/%s: stream of %d reports every %v, trail p50 %.1f p90 %.1f max %.1f ms (%d samples), the label at the last cell after %.1f ms, CPU %.0f ms/s",
		rig.round, streamN, gap, msOf(pct(0.5)), msOf(pct(0.9)), msOf(pct(1)), len(trail), msOf(streamLatency), msOf(streamCPU)/streamSecs)

	if limit := 6 * period; burstLatency > limit {
		t.Errorf("after a burst of %d reports the label reached the last cell after %v, over %v", burstN, burstLatency, limit)
	}
	if limit := 4 * period; streamLatency > limit {
		t.Errorf("after the stream the label reached the last cell after %v, over %v", streamLatency, limit)
	}
	if limit := 4 * period; pct(0.9) > limit {
		t.Errorf("during the stream the label trailed the pointer by %v (p90), over %v", pct(0.9), limit)
	}
}

func msOf(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }
