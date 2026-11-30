package tuie2e

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"tuios.dev/vt"
)

// The decorative motion, appearance.motion = full: an overlay fades in when it
// opens, and a working agent's row on the rail shimmers. Both are read off the
// cells the real binary sends, sampled while they move.

// fadeSample is the palette's title chip as one frame drew it.
type fadeSample struct {
	at time.Duration
	bg tuitest.Color
}

// sampleFade opens the palette and records the ground of its title chip on
// every screen that differs from the last, until the screen has held still for
// a while. The last sample is the chip as it settled.
func sampleFade(t *testing.T, term *tuitest.Terminal) []fadeSample {
	t.Helper()
	if err := term.SendKeys(legacyCtrlP); err != nil {
		t.Fatalf("open the palette: %v", err)
	}
	start := time.Now()
	var out []fadeSample
	lastChange := start
	for time.Since(start) < 3*time.Second {
		s := term.Screen()
		row, col, ok := textAt(s, paletteTitle, 0)
		if ok {
			bg := s.Cell(col, row).Bg
			if len(out) == 0 || out[len(out)-1].bg != bg {
				out = append(out, fadeSample{at: time.Since(start), bg: bg})
				lastChange = time.Now()
			}
		}
		if len(out) > 0 && time.Since(lastChange) > 400*time.Millisecond {
			return out
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("the palette never settled\n%s", term.Snapshot())
	return nil
}

// TestOverlayFadesIn opens the command palette with the motion level at full
// on a truecolor terminal and watches its title chip come up: at least one
// frame has to show the chip at a colour other than the one it settles on,
// and the settled colour has to be the one the palette draws with no motion
// at all. Closing is instant: once the title is gone the screen does not
// change again.
//
// At 256 colours, and at the basic level, the chip is drawn at its final
// colour from its first frame.
//
// How this could pass wrongly, written down first:
//   - The in-between colour could be a frame of something else, such as the
//     title drawn before its chip: a sample is taken only once the title text
//     is on screen, and only its chip's ground is compared.
//   - A slow machine could coalesce the whole fade into one frame and the
//     test would then call a working fade broken. The palette is opened up to
//     three times and one fade seen is enough; a build with no fade shows
//     none in any of the three, which is the negative control.
//   - The settled colour could itself be wrong (a fade that never finishes):
//     it is compared with the chip of a client running with motion none.
func TestOverlayFadesIn(t *testing.T) {
	type run struct {
		name  string
		env   []string
		args  []string
		fades bool
	}
	runs := []run{
		{name: "truecolor-full", env: []string{"TERM=xterm-256color", "COLORTERM=truecolor"}, fades: true},
		{name: "256-full", env: []string{"TERM=xterm-256color", "COLORTERM="}},
		{name: "truecolor-basic", env: []string{"TERM=xterm-256color", "COLORTERM=truecolor"}, args: []string{"basic"}},
	}
	for _, r := range runs {
		t.Run(r.name, func(t *testing.T) {
			// The settled chip, from a client that never animates.
			still := startMotionClient(t, r.env, "none")
			settled := sampleFade(t, still)
			want := settled[len(settled)-1].bg
			if len(settled) != 1 {
				t.Fatalf("with motion none the chip changed colour while opening: %+v", settled)
			}

			level := "full"
			if len(r.args) > 0 {
				level = r.args[0]
			}
			term := startMotionClient(t, r.env, level)
			dir := artifactDir(t)
			var seen []fadeSample
			faded := false
			for attempt := range 3 {
				seen = sampleFade(t, term)
				saveArtifact(t, term, dir, fmt.Sprintf("open-%d", attempt))
				if got := seen[len(seen)-1].bg; got != want {
					t.Fatalf("the chip settled at %+v, and a client with no motion draws %+v\n%s", got, want, term.SnapshotStyled())
				}
				faded = len(seen) > 1
				closeAndHold(t, term)
				if faded || !r.fades {
					break
				}
			}
			t.Logf("chip grounds while opening: %+v", seen)
			if r.fades && !faded {
				t.Fatalf("the palette appeared at its final colour on every one of three opens; no fade was drawn")
			}
			if !r.fades && faded {
				t.Fatalf("the palette faded in where it must not: %+v", seen)
			}
		})
	}
}

// startMotionClient starts a client at the given motion level with the
// shipped looks and one pane, in window management mode.
func startMotionClient(t *testing.T, env []string, level string) *tuitest.Terminal {
	t.Helper()
	base := t.TempDir()
	killDaemon(t, base)
	useShippedLooks(base)
	writeConfig(t, base, "[startup]\ntiled = true\n[appearance]\nmotion = \""+level+"\"\n")
	if out, err := tuiosCLI(t, base, "new", "e2e-motion", "--detach"); err != nil {
		t.Fatalf("create session: %v\n%s", err, out)
	}
	term := startIn(t, base, startOpts{args: []string{"attach", "e2e-motion"}, shippedLooks: true, env: env, animations: true})
	if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 1 }, bootTimeout); err != nil {
		t.Fatalf("client never attached: %v\n%s", err, term.Snapshot())
	}
	windowManagementMode(t, term)
	if err := term.WaitStable(uiTimeout); err != nil {
		t.Fatalf("screen never settled: %v", err)
	}
	return term
}

// closeAndHold closes the palette and requires the screen to stay as the
// first closed frame drew it: a closing overlay is not animated.
func closeAndHold(t *testing.T, term *tuitest.Terminal) {
	t.Helper()
	closePalette(t, term, "after sampling the fade")
	first := term.Snapshot()
	styled := term.SnapshotStyled()
	deadline := time.Now().Add(300 * time.Millisecond)
	for time.Now().Before(deadline) {
		if term.SnapshotStyled() != styled {
			t.Fatalf("the screen kept changing after the palette closed\nfirst:\n%s\nnow:\n%s", first, term.Snapshot())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// agentNameCells is where the working agent's name sits in the rail's agents
// section: the row under the section's header that carries the name.
func agentNameCells(s tuitest.Screen, name string) (row, col int, ok bool) {
	railX := railHeaderColumn(s)
	if railX < 0 {
		return 0, 0, false
	}
	_, rows := s.Size()
	for y := range rows {
		line := []rune(s.Line(y))
		if railX >= len(line) || !strings.HasPrefix(strings.TrimSpace(string(line[railX:])), "agents") {
			continue
		}
		for r := y + 1; r < min(y+4, rows); r++ {
			runes := []rune(s.Line(r))
			if railX >= len(runes) {
				continue
			}
			tail := string(runes[railX:])
			if before, _, ok := strings.Cut(tail, name); ok {
				return r, railX + len([]rune(before)), true
			}
		}
	}
	return 0, 0, false
}

// nameLook is how one frame drew the agent's name: every cell's ink and
// weight, as one comparable string.
func nameLook(s tuitest.Screen, row, col, n int) string {
	var b strings.Builder
	for x := col; x < col+n; x++ {
		c := s.Cell(x, row)
		fmt.Fprintf(&b, "%v/%v/%v;", c.Fg, c.Bold, c.Faint)
	}
	return b.String()
}

// sampleName records every distinct look of the name over d, and the screens
// of the first few, which are the frames worth looking at.
func sampleName(term *tuitest.Terminal, row, col, n int, d time.Duration) (map[string]bool, []tuitest.Screen) {
	looks := map[string]bool{}
	var frames []tuitest.Screen
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		s := term.Screen()
		l := nameLook(s, row, col, n)
		if !looks[l] && len(frames) < 6 {
			frames = append(frames, s)
		}
		looks[l] = true
		time.Sleep(3 * time.Millisecond)
	}
	return looks, frames
}

// TestWorkingAgentRowShimmers holds the working shimmer to its rules.
//
//   - A working agent's name on the rail changes look over time: its ink in
//     truecolor, faint and bold at 16 colours.
//   - When the agent stops working the name holds still, and the client stops
//     writing to the terminal: the motion clock has no reason to run.
//   - With motion none the working name never moves.
//
// How this could pass wrongly, written down first:
//   - The name could change for another reason, such as the elapsed figure
//     beside it ticking over. Only the name's own cells are compared, and the
//     elapsed figure is on the far side of the row.
//   - The name found could be the pane's row in the terminals section, which
//     never shimmers. It is looked for under the agents header only.
//   - The stop could be judged too early, while the last shimmer frame is
//     still in flight: the check waits for the idle glyph and then a settle
//     before it starts counting bytes.
//
// Frames are saved under artifactDir, including PNGs from tuios.dev/shot.
func TestWorkingAgentRowShimmers(t *testing.T) {
	for _, d := range []chromeDepth{chromeDepths[0], chromeDepths[2]} {
		for _, level := range []string{"full", "none"} {
			t.Run(d.name+"-"+level, func(t *testing.T) {
				shimmerRun(t, d, level)
			})
		}
	}
}

func shimmerRun(t *testing.T, d chromeDepth, level string) {
	const name = "shimworker"
	base := t.TempDir()
	killDaemon(t, base)
	useShippedLooks(base)
	writeConfig(t, base, "[startup]\ntiled = true\n[appearance]\nmotion = \""+level+"\"\n")
	if out, err := tuiosCLI(t, base, "new", "shim", "--detach"); err != nil {
		t.Fatalf("create session: %v\n%s", err, out)
	}
	if out, err := tuiosCLI(t, base, "set-window", "-s", "shim", "--name", name); err != nil {
		t.Fatalf("name the pane: %v\n%s", err, out)
	}
	if out, err := tuiosCLI(t, base, "set-agent-state", "-s", "shim", "working", "--harness", "claude-code"); err != nil {
		t.Fatalf("set-agent-state: %v\n%s", err, out)
	}
	var wire byteCounter
	term := startIn(t, base, startOpts{args: []string{"attach", "shim"}, shippedLooks: true, env: d.env, animations: true, out: &wire})
	var row, col int
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		var ok bool
		row, col, ok = agentNameCells(s, name)
		return ok
	}, bootTimeout); err != nil {
		t.Fatalf("the working agent never reached the rail: %v\n%s", err, term.Snapshot())
	}
	dir := artifactDir(t)
	host := hostPalette(t, "")
	n := len(name)

	looks, frames := sampleName(term, row, col, n, 2500*time.Millisecond)
	saveArtifact(t, term, dir, "working")
	for i, f := range frames {
		savePNG(t, f, host, dir, fmt.Sprintf("working-%d", i))
	}
	t.Logf("distinct looks of the working name over 2.5s: %d", len(looks))
	switch level {
	case "full":
		if len(looks) < 3 {
			t.Fatalf("the working name took %d looks over 2.5s; the shimmer is not moving\n%s", len(looks), term.SnapshotStyled())
		}
		if d.name == "16" {
			faint := false
			for l := range looks {
				faint = faint || strings.Contains(l, "/true;")
			}
			if !faint {
				t.Fatalf("no 16-colour frame of the working name used faint or bold\n%s", term.SnapshotStyled())
			}
		}
	default:
		if len(looks) != 1 {
			t.Fatalf("with motion none the working name took %d looks\n%s", len(looks), term.SnapshotStyled())
		}
	}

	// The agent stops: the name settles and the client goes quiet.
	if out, err := tuiosCLI(t, base, "set-agent-state", "-s", "shim", "idle"); err != nil {
		t.Fatalf("set-agent-state idle: %v\n%s", err, out)
	}
	time.Sleep(time.Second)
	if err := term.WaitStable(uiTimeout); err != nil {
		t.Fatalf("screen never settled after the agent stopped: %v", err)
	}
	r2, c2, ok := agentNameCells(term.Screen(), name)
	if !ok {
		t.Fatalf("the agent left the rail\n%s", term.Snapshot())
	}
	if still, _ := sampleName(term, r2, c2, n, time.Second); len(still) != 1 {
		t.Fatalf("an idle agent's name took %d looks in a second\n%s", len(still), term.SnapshotStyled())
	}
	before := wire.n.Load()
	time.Sleep(2 * time.Second)
	if wrote := wire.n.Load() - before; wrote > idleWireBudget/5 {
		t.Fatalf("with no working agent the client wrote %d bytes in 2s; the shimmer clock kept running", wrote)
	}
	saveArtifact(t, term, dir, "idle")
}

// TestFullMotionWithoutAgentsStaysIdle is TestIdleCostStaysLow at the motion
// level people get by default: three idle shells, no agent anywhere, motion
// full. Nothing moves, so nothing may be written.
//
// Bytes alone cannot see a timer that redraws the same frame, since nothing
// changed reaches the wire, so the client's own count of motion clock frames
// is read too, and it has to be zero.
func TestFullMotionWithoutAgentsStaysIdle(t *testing.T) {
	var wire byteCounter
	statsPath := filepath.Join(t.TempDir(), "tickstats")
	term, _ := start(t, startOpts{out: &wire, animations: true, env: []string{"TUIOS_STATS_FILE=" + statsPath}})
	waitBoot(t, term)
	newWindow(t, term)
	newWindow(t, term)
	newWindow(t, term)
	waitWindowCount(t, term, 3, "opening three idle shells")
	if err := term.WaitStable(uiTimeout); err != nil {
		t.Fatalf("screen never settled before idle: %v\n%s", err, term.Snapshot())
	}
	before := wire.n.Load()
	time.Sleep(5 * time.Second)
	idle := wire.n.Load() - before
	t.Logf("idle wire bytes over 5s at motion full: %d (budget %d)", idle, idleWireBudget)
	if idle > idleWireBudget {
		t.Fatalf("idle at motion full wrote %d bytes (budget %d)\n%s", idle, idleWireBudget, term.Snapshot())
	}
	if err := term.SendKeys(tuitest.Ctrl('b'), "q"); err != nil {
		t.Fatalf("send leader q: %v", err)
	}
	waitExit(t, term, "idle motion test quit")
	data, err := os.ReadFile(statsPath)
	if err != nil {
		t.Fatalf("read tick stats: %v", err)
	}
	stats := strings.TrimSpace(string(data))
	t.Logf("tick stats: %s", stats)
	if !strings.Contains(stats, " motion=") {
		t.Fatalf("the stats file has no motion count: %q", stats)
	}
	if parseTickStats(stats)["motion"] != 0 {
		t.Fatalf("the motion clock ran with nothing moving: %q", stats)
	}
}

// Layout motion: a tiled pane slides from where it is drawn to where the
// layout puts it, and goes one way only. The client's render trace records
// every pane's rectangle in every frame it composes, and the host stream is
// replayed one presented frame at a time, so a pane that jumps ahead for a
// frame and then comes back is seen in both.

// hostTape records everything the client sends the host, from the start, so
// the stream can be replayed into an emulator one presented frame at a time.
type hostTape struct {
	mu   sync.Mutex
	b    bytes.Buffer
	full bool
}

const hostTapeLimit = 64 << 20

func (h *hostTape) Write(p []byte) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.b.Len()+len(p) > hostTapeLimit {
		h.full = true
		return len(p), nil
	}
	h.b.Write(p)
	return len(p), nil
}

func (h *hostTape) len() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.b.Len()
}

// mark is the tape position after every byte term has read so far. A tape
// position taken after a wait on the screen must come from here, not from
// len: tuitest feeds a chunk to its screen and wakes the waiters before it
// copies the chunk to the tape, so for a moment the screen shows bytes the
// tape does not hold yet. A position read in that moment falls inside the
// frame the wait saw, and that frame then counts as the first one after it.
func (h *hostTape) mark(t failer, term *tuitest.Terminal) int {
	t.Helper()
	read, _ := term.Progress()
	waitUntil(t, "the host tape holds what the screen shows", uiTimeout, func() (bool, string) {
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.full || int64(h.b.Len()) >= read, fmt.Sprintf("%d of %d bytes on the tape", h.b.Len(), read)
	})
	return int(read)
}

func (h *hostTape) bytes() ([]byte, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]byte(nil), h.b.Bytes()...), h.full
}

// presentedRows replays the tape and returns one row of the screen as the
// host showed it at from, then one at the close of every synchronized update
// that ends after from: the row as each frame a conforming host presents
// shows it, and as no other. The row at from comes first because a loaded
// client may never send its first frame of a transition: the renderer writes
// only the newest frame it holds, so the frame equal to the screen already
// shown can be passed over, and the screen at from is then the starting value.
func presentedRows(tape []byte, cols, rows, row, from int) []string {
	emu := vt.NewEmulator(cols, rows)
	var out []string
	pos := 0
	shown := false
	for {
		i := bytes.Index(tape[pos:], syncEnd)
		if i < 0 {
			return out
		}
		end := pos + i + len(syncEnd)
		if end > from && !shown {
			shown = true
			out = append(out, emuRow(emu, cols, row))
		}
		_, _ = emu.Write(tape[pos:end])
		pos = end
		if end <= from {
			continue
		}
		out = append(out, emuRow(emu, cols, row))
	}
}

// emuRow is one row of emu's screen, a space for each empty cell.
func emuRow(emu *vt.Emulator, cols, row int) string {
	var sb strings.Builder
	for x := range cols {
		if c := emu.CellAt(x, row); c != nil && c.Content != "" {
			sb.WriteString(c.Content)
		} else {
			sb.WriteString(" ")
		}
	}
	return sb.String()
}

// drawnRect is a pane's rectangle as one frame drew it.
type drawnRect struct{ X, Y, W, H int }

// traceFrames reads the frame lines the render trace wrote after offset:
// each frame's pane rectangles by short window id. syncs counts, for each
// frame, the state syncs that touched the given pane before it.
type traceFrame struct {
	anims int
	panes map[string]drawnRect
	// syncs is how many state syncs for watched were applied since the
	// previous frame.
	syncs int
}

func readTraceFrames(t *testing.T, path string, offset int64, watched string) []traceFrame {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read the render trace: %v", err)
	}
	if int64(len(body)) < offset {
		t.Fatalf("the render trace shrank from %d to %d bytes", offset, len(body))
	}
	var frames []traceFrame
	pendingSyncs := 0
	for line := range strings.SplitSeq(string(body[offset:]), "\n") {
		if watched != "" && strings.Contains(line, " sync ") && strings.Contains(line, "id="+watched+" ") {
			pendingSyncs++
			continue
		}
		_, rest, ok := strings.Cut(line, " frame anims=")
		if !ok {
			continue
		}
		fields := strings.Fields(rest)
		f := traceFrame{panes: map[string]drawnRect{}, syncs: pendingSyncs}
		pendingSyncs = 0
		f.anims, _ = strconv.Atoi(fields[0])
		for _, p := range fields[1:] {
			id, nums, ok := strings.Cut(p, "=")
			if !ok {
				continue
			}
			var r drawnRect
			if _, err := fmt.Sscanf(nums, "%d,%d,%d,%d", &r.X, &r.Y, &r.W, &r.H); err == nil {
				f.panes[id] = r
			}
		}
		frames = append(frames, f)
	}
	return frames
}

func fileSize(t *testing.T, path string) int64 {
	t.Helper()
	st, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return st.Size()
}

// oneWay checks a sequence of values a transition drew: it starts at from,
// ends at to, never moves back toward from, and passes through at least
// three values in between, so the change was a slide and not a cut. It
// returns what is wrong, or "".
func oneWay(seq []int, from, to int) string {
	if len(seq) == 0 {
		return "no frames"
	}
	if seq[0] != from {
		return fmt.Sprintf("the first frame drew %d, want the starting %d", seq[0], from)
	}
	if seq[len(seq)-1] != to {
		return fmt.Sprintf("the last frame drew %d, want the target %d", seq[len(seq)-1], to)
	}
	dir := 1
	if to < from {
		dir = -1
	}
	for i := 1; i < len(seq); i++ {
		if (seq[i]-seq[i-1])*dir < 0 {
			return fmt.Sprintf("frame %d went back from %d to %d", i, seq[i-1], seq[i])
		}
		// Reaching the target and then leaving it is the same fault seen
		// from the other end: an early jump to the final size.
		if seq[i-1] == to && seq[i] != to {
			return fmt.Sprintf("frame %d reached the target %d early and left it again for %d", i-1, to, seq[i])
		}
	}
	between := map[int]bool{}
	for _, v := range seq {
		if v != from && v != to {
			between[v] = true
		}
	}
	if len(between) < 3 {
		return fmt.Sprintf("only %d values between %d and %d: the pane was cut, not slid", len(between), from, to)
	}
	return ""
}

// compactSeq drops repeats, so a sequence reads as the moves it made.
func compactSeq(seq []int) []int {
	var out []int
	for _, v := range seq {
		if len(out) == 0 || out[len(out)-1] != v {
			out = append(out, v)
		}
	}
	return out
}

// TestTiledPanesMoveOneWay opens a second pane next to a first in a BSP
// daemon session, swaps the two, and closes the second, with animations on.
// In each transition the first pane's rectangle, read from every frame the
// client composed, has to move from where it was to where the layout puts it
// in one direction, through in-between frames, and never jump ahead and back.
//
// The bug it pins: while the new pane opened, the first pane stayed full
// width, flashed to half width for a frame, went back to full width and then
// slid to half. The new pane's shell reported its directory (OSC 7, as fish
// and most prompts do) and the daemon broadcast the session. The broadcast
// carried this client's own layout, with each pane at its target, and the
// client wrote those rectangles over the panes that were still sliding and
// resized their guests. The next animation step drew them mid-slide again.
//
// How this could pass wrongly, written down first:
//   - No broadcast could land during the slide, and the client would never be
//     asked to adopt a rectangle. The new pane's shell reports a directory
//     every 40ms for the length of the slide, and the trace has to show a
//     state sync for the first pane between two frames of its slide.
//   - The trace could record rectangles the screen never shows. The open is
//     also read off the host stream at the close of every synchronized
//     update: the first pane's right edge on its top row has to move one way.
//   - A transition that is a cut has no reversal to find. Each one has to
//     pass through at least three values in between.
func TestTiledPanesMoveOneWay(t *testing.T) {
	cols, rows := 120, 40
	tape := &hostTape{}
	trace := filepath.Join(t.TempDir(), "render-trace.log")
	initFile := filepath.Join(t.TempDir(), "shrc")
	// Six directory reports over about a quarter of a second, each to a new
	// directory, so the daemon has a change to broadcast throughout a slide.
	shrc := `i=0; while [ $i -lt 6 ]; do printf '\033]7;file://localhost/tmp/%s\033\\' $i; i=$((i+1)); sleep 0.04; done` + "\n"
	if err := os.WriteFile(initFile, []byte(shrc), 0o644); err != nil {
		t.Fatalf("write the shell rc: %v", err)
	}
	term, base := start(t, startOpts{cols: cols, rows: rows, args: []string{"new", "e2e-motion"}, animations: true, out: tape,
		env: []string{"ENV=" + initFile, "TUIOS_RENDER_TRACE=" + trace}})
	killDaemon(t, base)
	waitBoot(t, term)
	newWindow(t, term)
	enableTiling(t, term)
	if err := term.WaitStable(uiTimeout); err != nil {
		t.Fatalf("screen never settled: %v", err)
	}
	dir := artifactDir(t)

	// The first pane, alone on the screen.
	settled := readTraceFrames(t, trace, 0, "")
	if len(settled) == 0 {
		t.Fatalf("the render trace holds no frames")
	}
	last := settled[len(settled)-1]
	if len(last.panes) != 1 {
		t.Fatalf("want one pane before the open, the last frame drew %v", last.panes)
	}
	var first string
	var full drawnRect
	for id, r := range last.panes {
		first, full = id, r
	}

	// step runs one transition and returns the frames it composed.
	step := func(name string, act func()) []traceFrame {
		t.Helper()
		mark := fileSize(t, trace)
		act()
		if err := term.WaitStable(uiTimeout); err != nil {
			t.Fatalf("%s: screen never settled: %v", name, err)
		}
		frames := readTraceFrames(t, trace, mark, first)
		var b strings.Builder
		for _, f := range frames {
			fmt.Fprintf(&b, "anims=%d syncs=%d %v\n", f.anims, f.syncs, f.panes)
		}
		_ = os.WriteFile(filepath.Join(dir, name+"-frames.txt"), []byte(b.String()), 0o644)
		saveArtifact(t, term, dir, name)
		return frames
	}
	firstPane := func(frames []traceFrame, pick func(drawnRect) int) []int {
		var seq []int
		for _, f := range frames {
			if r, ok := f.panes[first]; ok {
				seq = append(seq, pick(r))
			}
		}
		return seq
	}
	width := func(r drawnRect) int { return r.W }
	left := func(r drawnRect) int { return r.X }

	// Open: the first pane narrows from the full box to its half.
	tapeMark := tape.mark(t, term)
	opened := step("open", func() { newWindow(t, term) })
	half := opened[len(opened)-1].panes[first]
	widths := firstPane(opened, width)
	t.Logf("open: first pane widths %v", compactSeq(widths))
	if msg := oneWay(widths, full.W, half.W); msg != "" {
		t.Errorf("open: the first pane's width %s: %v", msg, compactSeq(widths))
	}
	// The broadcast has to have landed while the pane was sliding, or the
	// open never asked the client to adopt anything.
	slideSyncs := 0
	for i, f := range opened {
		if i > 0 && opened[i-1].anims > 0 && f.anims > 0 {
			slideSyncs += f.syncs
		}
	}
	if slideSyncs == 0 {
		t.Errorf("open: no state sync for the first pane landed during its slide, so this run proves nothing")
	}

	// The same open as the host presented it: the first pane's right edge is
	// the first border cell right of its left border on its top row. Where
	// the new pane is drawn over it, that is the new pane's left edge, which
	// moves the same way.
	raw, full2 := tape.bytes()
	if full2 {
		t.Fatalf("the host tape filled up")
	}
	// The stream and the offset the open starts at, so the frames can be
	// replayed and drawn again outside the test.
	_ = os.WriteFile(filepath.Join(dir, "host-stream.bin"), raw, 0o644)
	_ = os.WriteFile(filepath.Join(dir, "open-offset.txt"), []byte(strconv.Itoa(tapeMark)+"\n"), 0o644)
	var edges []int
	for _, row := range presentedRows(raw, cols, rows, full.Y, tapeMark) {
		for x, r := range []rune(row) {
			if x > full.X && strings.ContainsRune("│╮╭┐┌", r) {
				edges = append(edges, x)
				break
			}
		}
	}
	t.Logf("open: presented right edges %v", compactSeq(edges))
	if msg := oneWay(edges, full.X+full.W-1, half.X+half.W-1); msg != "" {
		t.Errorf("open: on the host, the first pane's right edge %s: %v", msg, compactSeq(edges))
	}

	// Swap: the focus is on the new pane, on the right. H trades it with the
	// first pane, which slides right into its slot.
	swapped := step("swap", func() {
		if err := term.SendKeys("H"); err != nil {
			t.Fatalf("send H: %v", err)
		}
	})
	lefts := firstPane(swapped, left)
	t.Logf("swap: first pane left edges %v", compactSeq(lefts))
	slot := swapped[len(swapped)-1].panes[first]
	if slot.X <= half.X {
		t.Errorf("swap: the first pane ended at x=%d, want it right of x=%d", slot.X, half.X)
	}
	if msg := oneWay(lefts, half.X, slot.X); msg != "" {
		t.Errorf("swap: the first pane's left edge %s: %v", msg, compactSeq(lefts))
	}

	// Close: the focused new pane closes and the first pane takes the box.
	closed := step("close", func() { closeFocusedWindow(t, term, 1) })
	widths = firstPane(closed, width)
	lefts = firstPane(closed, left)
	t.Logf("close: first pane widths %v, left edges %v", compactSeq(widths), compactSeq(lefts))
	if msg := oneWay(widths, slot.W, full.W); msg != "" {
		t.Errorf("close: the first pane's width %s: %v", msg, compactSeq(widths))
	}
	if msg := oneWay(lefts, slot.X, full.X); msg != "" {
		t.Errorf("close: the first pane's left edge %s: %v", msg, compactSeq(lefts))
	}
}

// The workspace slide: a switch to a higher workspace number moves the
// workspace being left out to the left while the new one comes in from the
// right, and a lower number the other way. Read off the host stream the real
// binary sends, replayed one presented frame at a time.
//
// How this could pass wrongly, written down first:
//   - A frame could show both workspaces for a reason other than a slide, such
//     as a half drawn frame. Only frames a host presents (the close of a
//     synchronized update) are read, and every mixed frame has to keep the old
//     workspace on one side and the new one on the other, with the seam moving
//     one way.
//   - The rail and the dock could slide with the panes and still show two
//     workspaces. The columns left of the pane area and the dock row of every
//     mixed frame have to match the settled frame's.
//   - A slide could end one frame short and leave a column of the old
//     workspace behind. The last presented frame has to equal the settled
//     screen and hold none of the old workspace's cells.
//   - Keys typed during the slide could reach the old pane, or wait for the
//     slide to end. The keys are sent once a mixed frame is on the screen,
//     and their output has to land in the new pane alone.
//   - With motion none the slide could still run for one frame. No presented
//     frame of that run may show both workspaces.
//
// Frames, the host stream and PNGs are saved under artifactDir.

const (
	slideCols, slideRows = 120, 36
	slideOldMark         = 'A'
	slideNewMark         = 'B'
)

// slideScreen is one presented frame, copied out of the replaying emulator so
// it can be kept and drawn as a PNG.
type slideScreen struct {
	cols, rows int
	cells      []tuitest.Cell
}

func (s *slideScreen) Size() (int, int) { return s.cols, s.rows }
func (s *slideScreen) Cell(x, y int) tuitest.Cell {
	if x < 0 || y < 0 || x >= s.cols || y >= s.rows {
		return tuitest.Cell{}
	}
	return s.cells[y*s.cols+x]
}
func (s *slideScreen) Cursor() (int, int, bool) { return 0, 0, false }
func (s *slideScreen) ExitCode() (int, bool)    { return 0, false }
func (s *slideScreen) Line(y int) string {
	var b strings.Builder
	for x := range s.cols {
		c := s.Cell(x, y)
		switch {
		case c.Width == 0 && c.Content == "":
		case c.Content == "":
			b.WriteByte(' ')
		default:
			b.WriteString(c.Content)
		}
	}
	return strings.TrimRight(b.String(), " ")
}
func (s *slideScreen) Text() string {
	lines := make([]string, s.rows)
	for y := range s.rows {
		lines[y] = s.Line(y)
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

func slideColor(c color.Color) tuitest.Color {
	switch v := c.(type) {
	case nil:
		return tuitest.Color{}
	case ansi.BasicColor:
		return tuitest.Color{Kind: tuitest.ColorIndexed, Index: uint8(v)}
	case ansi.IndexedColor:
		return tuitest.Color{Kind: tuitest.ColorIndexed, Index: uint8(v)}
	default:
		r, g, b, _ := c.RGBA()
		return tuitest.Color{Kind: tuitest.ColorRGB, R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(b >> 8)}
	}
}

// presentedScreens replays the tape and returns the whole screen at the close
// of every synchronized update that ends after from.
func presentedScreens(tape []byte, cols, rows, from int) []*slideScreen {
	emu := vt.NewEmulator(cols, rows)
	var out []*slideScreen
	pos := 0
	for {
		i := bytes.Index(tape[pos:], syncEnd)
		if i < 0 {
			return out
		}
		end := pos + i + len(syncEnd)
		_, _ = emu.Write(tape[pos:end])
		pos = end
		if end <= from {
			continue
		}
		s := &slideScreen{cols: cols, rows: rows, cells: make([]tuitest.Cell, cols*rows)}
		for y := range rows {
			for x := range cols {
				c := emu.CellAt(x, y)
				if c == nil {
					continue
				}
				s.cells[y*cols+x] = tuitest.Cell{
					Content: c.Content, Width: c.Width,
					Fg: slideColor(c.Style.Fg), Bg: slideColor(c.Style.Bg),
					Bold:    c.Style.Attrs&uv.AttrBold != 0,
					Faint:   c.Style.Attrs&uv.AttrFaint != 0,
					Reverse: c.Style.Attrs&uv.AttrReverse != 0,
				}
			}
		}
		out = append(out, s)
	}
}

// slideMarks finds the two fills on a row: the last column of the old
// workspace's mark and the first of the new one's, -1 for either absent.
func slideMarks(line string, lo, hi int) (lastOld, firstNew int) {
	lastOld, firstNew = -1, -1
	for x, r := range []rune(line) {
		if x < lo || x >= hi {
			continue
		}
		switch r {
		case slideOldMark:
			lastOld = x
		case slideNewMark:
			if firstNew < 0 {
				firstNew = x
			}
		}
	}
	return lastOld, firstNew
}

// startSlideClient starts a daemon session with workspace 1 filled with A
// and workspace 2 filled with B, both shells, and attaches a client that
// records the host stream.
//
// extra is more appearance keys. It may set animation_speed, which is 50
// otherwise.
func startSlideClient(t *testing.T, level string, extra ...string) (*tuitest.Terminal, *hostTape, string) {
	t.Helper()
	base := t.TempDir()
	killDaemon(t, base)
	useShippedLooks(base)
	// At half speed the slide runs 400ms, so a loaded machine still presents
	// enough of its frames to read the direction off.
	speed := "animation_speed = 50\n"
	if len(extra) > 0 && strings.Contains(extra[0], "animation_speed") {
		speed = ""
	}
	writeConfig(t, base, "[startup]\ntiled = true\n[appearance]\nmotion = \""+level+"\"\n"+speed+strings.Join(extra, "\n")+"\n")
	const sess = "e2e-slide"
	if out, err := tuiosCLI(t, base, "new", sess, "--detach"); err != nil {
		t.Fatalf("create session: %v\n%s", err, out)
	}
	if out, err := tuiosCLI(t, base, "new-window", "-s", sess, "--workspace", "2", "--no-focus", "bee"); err != nil {
		t.Fatalf("open the pane on workspace 2: %v\n%s", err, out)
	}
	// Each workspace has its own ink, so a fade shows as colours between
	// the two.
	fill := func(w string, mark rune, rgb string) {
		line := fmt.Sprintf(`clear; yes "$(printf '\033[38;2;%sm')%s" | head -n 80`+"\n", rgb, strings.Repeat(string(mark), 150))
		if out, err := tuiosCLI(t, base, "send-text", "-s", sess, "-w", w, line); err != nil {
			t.Fatalf("fill pane %s: %v\n%s", w, err, out)
		}
	}
	fill("0", slideOldMark, "220;40;40")
	fill("bee", slideNewMark, "40;80;230")
	tape := &hostTape{}
	term := startIn(t, base, startOpts{args: []string{"attach", sess}, cols: slideCols, rows: slideRows,
		shippedLooks: true, animations: true, out: tape, env: []string{"TERM=xterm-256color", "COLORTERM=truecolor"}})
	if err := term.WaitForText(strings.Repeat(string(slideOldMark), 20), bootTimeout); err != nil {
		t.Fatalf("workspace 1 never showed its fill: %v\n%s", err, term.Snapshot())
	}
	if err := term.WaitStable(uiTimeout); err != nil {
		t.Fatalf("screen never settled: %v", err)
	}
	return term, tape, base
}

// slideResult is one switch as the host presented it.
type slideResult struct {
	frames []*slideScreen
	// mixed are the indexes of frames that show both workspaces on the probe
	// row, and seams the first column of the new workspace's mark on each.
	mixed []int
	seams []int
	final *slideScreen
}

// runSlide presses the switch key and reads back every frame presented until
// the screen settles. During, when set, runs as soon as a frame on the
// screen shows both workspaces.
func runSlide(t *testing.T, term *tuitest.Terminal, tape *hostTape, key rune, newMark rune, during func()) slideResult {
	t.Helper()
	return runSlideBy(t, term, tape, func() {
		if err := term.SendKeys(tuitest.Alt(key)); err != nil {
			t.Fatalf("press alt+%c: %v", key, err)
		}
	}, newMark, during)
}

// runSlideBy is runSlide with the switch made by switchFn.
func runSlideBy(t *testing.T, term *tuitest.Terminal, tape *hostTape, switchFn func(), newMark rune, during func()) slideResult {
	t.Helper()
	mark := tape.mark(t, term)
	switchFn()
	probe := slideRows / 2
	oldMark := slideOldMark
	if newMark == slideOldMark {
		oldMark = slideNewMark
	}
	if during != nil {
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			line := term.Screen().Line(probe)
			if strings.ContainsRune(line, oldMark) && strings.ContainsRune(line, newMark) {
				during()
				during = nil
				break
			}
			time.Sleep(time.Millisecond)
		}
		if during != nil {
			t.Fatalf("no frame on the screen showed both workspaces, so nothing was typed mid-slide")
		}
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return !strings.ContainsRune(s.Line(probe), oldMark)
	}, uiTimeout); err != nil {
		t.Fatalf("the old workspace never left the screen: %v\n%s", err, term.Snapshot())
	}
	if err := term.WaitStable(uiTimeout); err != nil {
		t.Fatalf("screen never settled after the switch: %v", err)
	}
	raw, full := tape.bytes()
	if full {
		t.Fatalf("the host tape filled up")
	}
	frames := presentedScreens(raw, slideCols, slideRows, mark)
	if len(frames) == 0 {
		t.Fatalf("no frame was presented after the switch")
	}
	r := slideResult{frames: frames, final: frames[len(frames)-1]}
	for i, f := range frames {
		lastOld, firstNew := slideMarks(f.Line(probe), 0, slideCols)
		if lastOld >= 0 && firstNew >= 0 {
			r.mixed = append(r.mixed, i)
			r.seams = append(r.seams, firstNew)
		}
	}
	return r
}

// slidePaneArea is the pane area of a settled frame that shows one tiled
// pane filled with mark: the box from the pane's top left corner to its
// bottom right one, around every cell of the mark.
func slidePaneArea(s tuitest.Screen, mark rune) image.Rectangle {
	cols, rows := s.Size()
	box := image.Rectangle{}
	for y := range rows {
		for x := range cols {
			switch s.Cell(x, y).Content {
			case string(mark), "╭", "╯", "╮", "╰":
				box = box.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return box
}

// chromeOf is the text of every cell outside the pane area: the rail, the
// dock and anything else that must not move. Colours are left out, since a
// notice in the dock counts down in colour while the slide runs.
func chromeOf(s tuitest.Screen, pane image.Rectangle) string {
	var b strings.Builder
	cols, rows := s.Size()
	for y := range rows {
		for x := range cols {
			if image.Pt(x, y).In(pane) {
				continue
			}
			b.WriteString(s.Cell(x, y).Content)
			b.WriteByte(';')
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func TestWorkspaceSwitchSlides(t *testing.T) {
	finals := map[string]string{}
	for _, level := range []string{"full", "none"} {
		t.Run(level, func(t *testing.T) {
			finals[level] = slideRun(t, level)
		})
	}
	if t.Failed() {
		return
	}
	if finals["full"] != finals["none"] {
		t.Fatalf("the settled pane area after the slides differs from the one after the cuts\nslide:\n%s\ncut:\n%s", finals["full"], finals["none"])
	}

	// appearance.workspace_transition and workspace_transition_ms.
	t.Run("fade", func(t *testing.T) {
		r := switchOnce(t, `workspace_transition = "fade"`+"\nanimation_speed = 25")
		t.Logf("fade: %d presented frames, %d blended, %d offset", len(r.frames), r.blended, len(r.mixed))
		if r.blended < 2 {
			t.Fatalf("only %d frames showed blended colours; the switch was a cut", r.blended)
		}
		if len(r.mixed) > 0 {
			t.Fatalf("%d frames showed both workspaces side by side; a fade has no offset", len(r.mixed))
		}
		r.requireExactFinal(t)
	})
	t.Run("transition-none", func(t *testing.T) {
		r := switchOnce(t, `workspace_transition = "none"`)
		if r.blended > 0 || len(r.mixed) > 0 {
			t.Fatalf("a cut presented %d blended and %d offset frames", r.blended, len(r.mixed))
		}
		r.requireExactFinal(t)
	})
	t.Run("duration", func(t *testing.T) {
		short := switchOnce(t, "workspace_transition_ms = 100\nanimation_speed = 100")
		long := switchOnce(t, "workspace_transition_ms = 1000\nanimation_speed = 100")
		cut := switchOnce(t, "workspace_transition_ms = 0")
		t.Logf("mid frames: 100ms %d, 1000ms %d, 0ms %d", len(short.mixed), len(long.mixed), len(cut.mixed))
		if len(long.mixed) <= len(short.mixed) {
			t.Fatalf("1000ms gave %d mid frames and 100ms gave %d; the longer one must give more", len(long.mixed), len(short.mixed))
		}
		if len(cut.mixed) > 0 {
			t.Fatalf("a length of 0 presented %d mid frames", len(cut.mixed))
		}
		cut.requireExactFinal(t)
	})
}

// switchResult is one alt+2 switch with the pane area compared by colour.
type switchResult struct {
	slideResult
	pane image.Rectangle
	// blended counts frames with a pane cell whose ink is neither
	// workspace's own.
	blended int
	settled tuitest.Screen
}

// switchOnce starts a client with the extra appearance keys, switches from
// workspace 1 to 2 and reads the frames back.
func switchOnce(t *testing.T, extra string) switchResult {
	t.Helper()
	term, tape, _ := startSlideClient(t, "full", extra)
	pane := slidePaneArea(term.Screen(), slideOldMark)
	mid := pane.Min.Add(pane.Size().Div(2))
	inkA := term.Screen().Cell(mid.X, mid.Y).Fg
	r := switchResult{pane: pane}
	// A fade keeps the text where it is, so waiting for the text to settle
	// is not enough: wait for the ink of workspace 2 itself, and a little
	// longer for the last frame.
	inkB := tuitest.Color{Kind: tuitest.ColorRGB, R: 40, G: 80, B: 230}
	from := tape.mark(t, term)
	if err := term.SendKeys(tuitest.Alt('2')); err != nil {
		t.Fatalf("press alt+2: %v", err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return s.Cell(mid.X, mid.Y).Fg == inkB && !strings.ContainsRune(s.Line(slideRows/2), slideOldMark)
	}, uiTimeout); err != nil {
		t.Fatalf("workspace 2 never showed its ink: %v\n%s", err, term.Snapshot())
	}
	time.Sleep(300 * time.Millisecond)
	if err := term.WaitStable(uiTimeout); err != nil {
		t.Fatalf("screen never settled: %v", err)
	}
	raw, full := tape.bytes()
	if full {
		t.Fatalf("the host tape filled up")
	}
	r.frames = presentedScreens(raw, slideCols, slideRows, from)
	if len(r.frames) == 0 {
		t.Fatalf("no frame was presented after the switch")
	}
	r.final = r.frames[len(r.frames)-1]
	for i, f := range r.frames {
		lastOld, firstNew := slideMarks(f.Line(slideRows/2), 0, slideCols)
		if lastOld >= 0 && firstNew >= 0 {
			r.mixed = append(r.mixed, i)
			r.seams = append(r.seams, firstNew)
		}
	}
	r.settled = term.Screen()
	if inkA == inkB {
		t.Fatalf("both workspaces show the same ink %v; the test cannot see a fade", inkA)
	}
	for _, f := range r.frames {
		for y := pane.Min.Y; y < pane.Max.Y; y++ {
			hit := false
			for x := pane.Min.X; x < pane.Max.X; x++ {
				c := f.Cell(x, y)
				if (c.Content == string(slideOldMark) || c.Content == string(slideNewMark)) && c.Fg != inkA && c.Fg != inkB {
					hit = true
					break
				}
			}
			if hit {
				r.blended++
				break
			}
		}
	}
	return r
}

// requireExactFinal fails unless the last presented frame holds the settled
// pane area, colours included.
func (r switchResult) requireExactFinal(t *testing.T) {
	t.Helper()
	for y := r.pane.Min.Y; y < r.pane.Max.Y; y++ {
		for x := r.pane.Min.X; x < r.pane.Max.X; x++ {
			if got, want := r.final.Cell(x, y), r.settled.Cell(x, y); got.Content != want.Content || got.Fg != want.Fg || got.Bg != want.Bg {
				t.Fatalf("the last frame differs from the settled screen at %d,%d: %+v, want %+v", x, y, got, want)
			}
		}
	}
}

func slideRun(t *testing.T, level string) string {
	term, tape, base := startSlideClient(t, level)
	dir := artifactDir(t)
	host := hostPalette(t, "")
	slides := level != "none"
	// The pane area, from workspace 1's one pane before any switch.
	pane := slidePaneArea(term.Screen(), slideOldMark)
	t.Logf("pane area %v", pane)

	check := func(name string, r slideResult, up bool) {
		t.Helper()
		_ = os.WriteFile(filepath.Join(dir, name+"-final.txt"), []byte(r.final.Text()), 0o644)
		savePNG(t, r.final, host, dir, name+"-final")
		t.Logf("%s: %d presented frames, %d show both workspaces, seams %v", name, len(r.frames), len(r.mixed), r.seams)
		if !slides {
			if len(r.mixed) > 0 {
				t.Fatalf("%s: with motion none %d frames showed both workspaces", name, len(r.mixed))
			}
			return
		}
		if len(r.mixed) < 3 {
			t.Fatalf("%s: only %d presented frames showed both workspaces; the switch was a cut", name, len(r.mixed))
		}
		// The strip: up to five frames of the slide, evenly picked.
		for k := range min(5, len(r.mixed)) {
			i := r.mixed[k*(len(r.mixed)-1)/max(min(5, len(r.mixed))-1, 1)]
			savePNG(t, r.frames[i], host, dir, fmt.Sprintf("%s-mid-%d", name, k))
			_ = os.WriteFile(filepath.Join(dir, fmt.Sprintf("%s-mid-%d.txt", name, k)), []byte(r.frames[i].Text()), 0o644)
		}
		// Against the first frame of the slide, not the settled one: a
		// switch from the command line puts a notice in the dock, which is
		// gone by the time the screen settles.
		ref := r.frames[r.mixed[0]]
		chrome := chromeOf(ref, pane)
		for n, i := range r.mixed {
			f := r.frames[i]
			// A is the workspace with the lower number, so it is on the left
			// both ways: leaving to the left on the way up, coming in from the
			// left on the way down.
			lastA, firstB := slideMarks(f.Line(slideRows/2), 0, slideCols)
			if lastA >= firstB {
				t.Fatalf("%s: frame %d has the A workspace at column %d, right of the B one at %d\n%s", name, i, lastA, firstB, f.Text())
			}
			if n > 0 {
				prev := r.seams[n-1]
				if up && r.seams[n] > prev || !up && r.seams[n] < prev {
					t.Fatalf("%s: the seam went back from column %d to %d at frame %d", name, prev, r.seams[n], i)
				}
			}
			if got := chromeOf(f, pane); got != chrome {
				gl, wl := strings.Split(got, "\n"), strings.Split(chrome, "\n")
				for y := range min(len(gl), len(wl)) {
					if gl[y] != wl[y] {
						t.Logf("row %d differs:\n got %q\nwant %q", y, f.Line(y), ref.Line(y))
					}
				}
				t.Fatalf("%s: frame %d moved the rail or the dock\n%s", name, i, f.Text())
			}
		}
		distinct := map[int]bool{}
		for _, s := range r.seams {
			distinct[s] = true
		}
		if len(distinct) < 3 {
			t.Fatalf("%s: the seam took %d places; want a slide through at least three", name, len(distinct))
		}
	}

	// Up: 1 to 2. The A workspace leaves to the left.
	up := runSlide(t, term, tape, '2', slideNewMark, nil)
	check("up", up, true)
	settled := term.Screen()
	if up.final.Text() != settled.Text() {
		t.Fatalf("up: the last presented frame is not the settled screen\npresented:\n%s\nscreen:\n%s", up.final.Text(), settled.Text())
	}
	if strings.ContainsRune(up.final.Text(), slideOldMark) {
		t.Fatalf("up: the settled frame still holds the old workspace\n%s", up.final.Text())
	}

	// Down: 2 to 1. The A workspace comes back in from the left.
	down := runSlide(t, term, tape, '1', slideOldMark, nil)
	check("down", down, false)
	if strings.ContainsRune(down.final.Text(), slideNewMark) {
		t.Fatalf("down: the settled frame still holds the old workspace\n%s", down.final.Text())
	}

	// Up again, typing as soon as the slide is on the screen. The keys go to
	// the pane on workspace 2 at once.
	const typed = "echo slid-$((6*7))"
	var during func()
	if slides {
		during = func() {
			if err := term.SendKeys(typed, tuitest.Enter); err != nil {
				t.Fatalf("type mid-slide: %v", err)
			}
		}
	}
	again := runSlide(t, term, tape, '2', slideNewMark, during)
	if !slides {
		if err := term.SendKeys(typed, tuitest.Enter); err != nil {
			t.Fatalf("type after the cut: %v", err)
		}
	}
	if err := term.WaitForText("slid-42", uiTimeout); err != nil {
		t.Fatalf("the keys typed during the switch never reached the new pane: %v\n%s", err, term.Snapshot())
	}
	if err := term.WaitStable(uiTimeout); err != nil {
		t.Fatalf("screen never settled after typing: %v", err)
	}
	saveArtifact(t, term, dir, "typed")
	if out, err := tuiosCLI(t, base, "capture-pane", "-s", "e2e-slide", "-w", "0"); err != nil {
		t.Fatalf("capture the workspace 1 pane: %v\n%s", err, out)
	} else if strings.Contains(out, "slid") {
		t.Fatalf("keys typed during the switch reached the pane on the old workspace:\n%s", out)
	}
	if slides {
		seen := false
		for _, i := range again.mixed {
			seen = seen || strings.Contains(again.frames[i].Text(), "slid-42")
		}
		t.Logf("typed: the new pane's answer was drawn while it slid in: %v", seen)
	}
	// From the command line: the switch reaches the client as a state sync
	// from the daemon, and slides all the same.
	cli := runSlideBy(t, term, tape, func() {
		if out, err := tuiosCLI(t, base, "select-workspace", "-s", "e2e-slide", "1"); err != nil {
			t.Fatalf("select-workspace: %v\n%s", err, out)
		}
	}, slideOldMark, nil)
	check("cli", cli, false)

	// Back mid-slide: alt+2 and, while it slides, alt+1. The slide turns
	// round where it is. A slide started again from the edge would move the
	// seam across most of the pane area in one frame.
	if slides {
		back := runSlide(t, term, tape, '2', slideOldMark, func() {
			// A kitty key reaches tuios at once, where the legacy ESC 1
			// waited out the escape timeout. Pressed on the slide's first
			// frame, it turns the slide before the seam has moved, and the
			// turn cannot be seen. So the press waits until the seam is a
			// fifth of the pane in.
			if err := term.WaitForDesc("the slide to cross a fifth of the pane", func(s tuitest.Screen) bool {
				_, first := slideMarks(s.Line(slideRows/2), 0, slideCols)
				return first >= 0 && first <= pane.Max.X-pane.Dx()/5
			}, 2*time.Second); err != nil {
				t.Fatalf("back: %v", err)
			}
			if err := term.SendKeys(tuitest.Alt('1')); err != nil {
				t.Fatalf("press alt+1 mid-slide: %v", err)
			}
		})
		t.Logf("back: %d presented frames, seams %v", len(back.frames), back.seams)
		turned := false
		for n := 1; n < len(back.seams); n++ {
			step := back.seams[n] - back.seams[n-1]
			if step > 0 {
				turned = true
			}
			if turned && step < 0 {
				t.Fatalf("back: the seam turned round twice: %v", back.seams)
			}
			if abs := max(step, -step); abs > pane.Dx()/3 {
				t.Fatalf("back: the seam jumped %d columns in one frame: %v", abs, back.seams)
			}
		}
		if !turned {
			t.Fatalf("back: the seam never turned round: %v", back.seams)
		}
		if strings.ContainsRune(back.final.Text(), slideNewMark) {
			t.Fatalf("back: the settled frame still holds workspace 2\n%s", back.final.Text())
		}
	}

	// The pane area alone: the rail names the run's own directory.
	var b strings.Builder
	final := term.Screen()
	for y := pane.Min.Y; y < pane.Max.Y; y++ {
		line := []rune(final.Line(y) + strings.Repeat(" ", slideCols))
		b.WriteString(string(line[pane.Min.X:pane.Max.X]))
		b.WriteByte('\n')
	}
	return b.String()
}

// zoomFrames starts a client with the extra config, opens a second pane on
// workspace 1, zooms it and reports how many presented frames fell between the
// split and the zoomed screen. Then it unzooms and switches workspace, and
// reports how many frames showed both workspaces.
func zoomFrames(t *testing.T, extra string) (zoomMid, slideMid int) {
	t.Helper()
	term, tape, base := startSlideClient(t, "full", extra)
	if out, err := tuiosCLI(t, base, "new-window", "-s", "e2e-slide", "second"); err != nil {
		t.Fatalf("open the second pane: %v\n%s", err, out)
	}
	if err := term.WaitStable(uiTimeout); err != nil {
		t.Fatalf("screen never settled: %v", err)
	}
	time.Sleep(time.Second)
	// Only the pane region counts. The dock and the rail change for reasons
	// of their own, such as a notice appearing.
	body := func(s tuitest.Screen) string {
		var b strings.Builder
		for y := 1; y < slideRows-3; y++ {
			b.WriteString(s.Line(y))
			b.WriteByte('\n')
		}
		return b.String()
	}
	split := body(term.Screen())
	from := tape.mark(t, term)
	if err := term.SendKeys(tuitest.Ctrl('b'), "z"); err != nil {
		t.Fatalf("zoom: %v", err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool { return body(s) != split }, uiTimeout); err != nil {
		t.Fatalf("the zoom never changed the screen: %v", err)
	}
	time.Sleep(time.Second)
	if err := term.WaitStable(uiTimeout); err != nil {
		t.Fatalf("screen never settled: %v", err)
	}
	raw, _ := tape.bytes()
	frames := presentedScreens(raw, slideCols, slideRows, from)
	zoomed := body(term.Screen())
	for _, f := range frames {
		if txt := body(f); txt != split && txt != zoomed {
			zoomMid++
		}
	}
	if err := term.SendKeys(tuitest.Ctrl('b'), "z"); err != nil {
		t.Fatalf("unzoom: %v", err)
	}
	time.Sleep(time.Second)
	r := runSlide(t, term, tape, '2', slideNewMark, nil)
	return zoomMid, len(r.mixed)
}

// With motion.zoom off the zoom is a cut, and the workspace slide still runs.
func TestMotionZoomOffKeepsWorkspaceSlide(t *testing.T) {
	onZoom, onSlide := zoomFrames(t, "[motion]\nzoom = \"on\"")
	offZoom, offSlide := zoomFrames(t, "[motion]\nzoom = \"off\"")
	t.Logf("zoom frames in between: on %d, off %d. slide frames: on %d, off %d", onZoom, offZoom, onSlide, offSlide)
	if onZoom < 10 {
		t.Fatalf("with motion.zoom on, only %d frames fell between the split and the zoom; the control shows no slide", onZoom)
	}
	// A cut can present one frame between, while the host draws a repaint.
	if offZoom > 1 {
		t.Errorf("with motion.zoom off, %d frames fell between the split and the zoom; want a cut", offZoom)
	}
	if offSlide < 2 {
		t.Errorf("with motion.zoom off, the workspace switch showed %d mixed frames; want a slide", offSlide)
	}
}
