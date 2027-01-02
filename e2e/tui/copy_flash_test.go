package tuie2e

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/testknob"
	"github.com/Gaurav-Gosain/tuitest"
)

const flashTestMs = 1000

type flashWrite struct {
	at  int64
	end int
}

type flashWire struct {
	mu     sync.Mutex
	data   []byte
	path   string
	writes []flashWrite
}

func (w *flashWire) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.data = append(w.data, p...)
	if w.path == "" {
		w.writes = append(w.writes, flashWrite{time.Now().UnixNano(), len(w.data)})
	}
	return len(p), nil
}

func recordFlash(t *testing.T, o *startOpts) {
	w := &flashWire{}
	if !simOn {
		w.path = filepath.Join(t.TempDir(), "times")
		o.env = append(o.env, testknob.Env+"=write_times="+w.path)
	}
	o.out = w
}

func (w *flashWire) recording(t *testing.T) ([]byte, []flashWrite) {
	t.Helper()
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.path == "" {
		return w.data, w.writes
	}
	b, err := os.ReadFile(w.path)
	if err != nil {
		t.Fatal(err)
	}
	var frames []flashWrite
	for line := range strings.Lines(string(b)) {
		var f flashWrite
		if _, err := fmt.Sscan(line, &f.at, &f.end); err != nil {
			t.Fatal(err)
		}
		if f.end > len(w.data) {
			t.Fatalf("The client wrote %d bytes. The terminal received %d.", f.end, len(w.data))
		}
		frames = append(frames, f)
	}
	return w.data, frames
}

type flashFrame struct {
	at           time.Duration
	peak         int
	lit          int
	refLo, refHi int
	art          string
	mask         [][]bool
}

func startFlashClient(t *testing.T, motion string, daemon bool) *tuitest.Terminal {
	t.Helper()
	return startFlashClientWith(t, motion, daemon, "")
}

func startFlashClientWith(t *testing.T, motion string, daemon bool, extra string) *tuitest.Terminal {
	t.Helper()
	base := t.TempDir()
	writeConfig(t, base, fmt.Sprintf(
		"[appearance]\nmotion = %q\n\n[appearance.selection]\nflash = true\nflash_ms = %d\nflash_style = \"horizontal\"\nflash_color = \"#ffffff\"\n",
		motion, flashTestMs)+extra)
	opts := startOpts{
		animations: true,
		env:        []string{"TERM=xterm-256color", "COLORTERM=truecolor"},
	}
	recordFlash(t, &opts)
	if !daemon {
		term := startIn(t, base, opts)
		waitBoot(t, term)
		newWindow(t, term)
		enterTerminalMode(t, term)
		return term
	}
	killDaemon(t, base)
	if out, err := tuiosCLI(t, base, "new", "e2e-flash", "--detach"); err != nil {
		t.Fatalf("create session: %v\n%s", err, out)
	}
	opts.args = []string{"attach", "e2e-flash"}
	term := startIn(t, base, opts)
	if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 1 }, bootTimeout); err != nil {
		t.Fatalf("client never attached: %v\n%s", err, term.Snapshot())
	}
	windowManagementMode(t, term)
	enterTerminalMode(t, term)
	return term
}

func luminance(c tuitest.Color) int {
	if c.Kind != tuitest.ColorRGB {
		return 0
	}
	return int(c.R)*299 + int(c.G)*587 + int(c.B)*114
}

func sampleFlash(t *testing.T, term *tuitest.Terminal, r0, r1, ref int, release func()) []flashFrame {
	t.Helper()
	frames, _ := sampleFlashMid(t, term, r0, r1, ref, release)
	return frames
}

func sampleFlashMid(t *testing.T, term *tuitest.Terminal, r0, r1, ref int, release func()) ([]flashFrame, tuitest.Screen) {
	t.Helper()
	cols, rows := term.Screen().Size()
	var mid tuitest.Screen
	type raw struct {
		at    time.Duration
		cells [][]tuitest.Color
	}
	var frames []raw
	grounds := func(s tuitest.Screen) [][]tuitest.Color {
		cells := make([][]tuitest.Color, r1-r0+1)
		for r := r0; r <= r1; r++ {
			row := make([]tuitest.Color, cols)
			for c := range cols {
				row[c] = s.Cell(c, r).Bg
			}
			cells[r-r0] = row
		}
		return cells
	}
	same := func(a, b [][]tuitest.Color) bool {
		for i := range a {
			for j := range a[i] {
				if a[i][j] != b[i][j] {
					return false
				}
			}
		}
		return true
	}
	var wire *flashWire
	for _, c := range castsOf(t) {
		if c.term == term {
			wire, _ = c.tee.out.(*flashWire)
		}
	}
	if wire == nil {
		t.Fatal("The client has no output recording.")
	}
	before := grounds(term.Screen())
	previous := before
	start := time.Now()
	release()
	if err := settleScreen(term, 3*flashTestMs*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	data, writes := wire.recording(t)
	p := castWriter{make(chan io.Writer, 1), make(chan struct{})}
	replay := tuitest.StartProgramT(t, p, tuitest.WithSize(cols, rows))
	play := <-p.out
	offset := 0
	for _, w := range writes {
		at := time.Duration(w.at - start.UnixNano())
		if at < 0 {
			continue
		}
		if _, err := play.Write(data[offset:w.end]); err != nil {
			t.Fatal(err)
		}
		offset = w.end
		s := replay.Screen()
		if mid == nil || at <= flashTestMs*time.Millisecond/2 {
			mid = s
		}
		cells := grounds(s)
		if !same(cells, previous) {
			frames = append(frames, raw{at: at, cells: cells})
			previous = cells
		}
	}
	if mid == nil {
		mid = term.Screen()
	}
	if len(frames) == 0 {
		frames = append(frames, raw{cells: previous})
	}
	settled := frames[len(frames)-1].cells
	out := make([]flashFrame, 0, len(frames))
	for _, f := range frames {
		ff := flashFrame{at: f.at, peak: -1, refLo: -1, refHi: -1}
		best := 0
		var art strings.Builder
		ff.mask = make([][]bool, len(f.cells))
		for ri, row := range f.cells {
			ff.mask[ri] = make([]bool, len(row))
			for c, bg := range row {
				l := luminance(bg)
				rise := l - luminance(settled[ri][c])
				lit := rise > 0 && l > luminance(before[ri][c])
				if lit {
					ff.lit++
					ff.mask[ri][c] = true
				}
				if r0+ri != ref {
					continue
				}
				switch {
				case lit:
					art.WriteByte('#')
				case bg.Kind != tuitest.ColorDefault:
					art.WriteByte('.')
				default:
					art.WriteByte(' ')
				}
				if lit {
					if ff.refLo < 0 {
						ff.refLo = c
					}
					ff.refHi = c
				}
				if lit && rise > best {
					best, ff.peak = rise, c
				}
			}
		}
		ff.art = strings.TrimRight(art.String(), " ")
		out = append(out, ff)
	}
	return out, mid
}

func logFlash(t *testing.T, frames []flashFrame) {
	t.Helper()
	for i, f := range frames {
		if i >= 90 {
			t.Logf("... %d more frames", len(frames)-i)
			return
		}
		art := f.art
		if len(art) > 110 {
			art = art[:110]
		}
		t.Logf("%4dms lit=%4d peak=%3d |%s", f.at.Milliseconds(), f.lit, f.peak, art)
	}
}

func checkSmoothSweep(t *testing.T, frames []flashFrame, textStart, textEnd int) {
	t.Helper()
	first, last := -1, -1
	for i, f := range frames {
		if f.lit > 0 {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 {
		t.Fatalf("no frame showed the sweep")
	}
	if last == len(frames)-1 {
		t.Fatal("The sweep did not end.")
	}
	lit := frames[first : last+1]
	if len(lit) < 20 {
		t.Errorf("the sweep reached the screen as %d frames over %dms; an animation needs at least 20",
			len(lit), flashTestMs)
	}
	var on, worst time.Duration
	for i := first; i <= last; i++ {
		f := frames[i]
		duration := frames[i+1].at - f.at
		worst = max(worst, duration)
		if f.refLo < 0 {
			continue
		}
		if f.refLo < textStart || f.refHi > textEnd {
			t.Errorf("at %v the light covered columns %d to %d; the text runs from %d to %d",
				f.at, f.refLo, f.refHi, textStart, textEnd)
			break
		}
		on += duration
	}
	t.Logf("%d frames, light on the text for %v, longest frame %v", len(lit), on, worst)
	if worst > 120*time.Millisecond {
		t.Errorf("the sweep stalled for %v between two frames", worst)
	}
	if on < flashTestMs*time.Millisecond/2 {
		t.Errorf("the light was on the text for %v of a %dms sweep", on, flashTestMs)
	}
	prev, lo, hi := -1, -1, -1
	for _, f := range lit {
		if f.peak < 0 {
			continue
		}
		if f.peak < prev {
			t.Errorf("the light moved back from column %d to %d at %v", prev, f.peak, f.at)
		}
		if lo < 0 {
			lo = f.peak
		}
		prev, hi = f.peak, f.peak
	}
	if lo < 0 || lo > textStart+(textEnd-textStart)/4 || hi < textEnd-(textEnd-textStart)/4 {
		t.Errorf("the light crossed columns %d to %d; the text runs from %d to %d", lo, hi, textStart, textEnd)
	}
}

func echoedRow(t *testing.T, term *tuitest.Terminal, text string) (row, col int) {
	t.Helper()
	findText(t, term, text)
	s := term.Screen()
	_, rows := s.Size()
	for r := rows - 1; r >= 0; r-- {
		line := s.Line(r)
		before, _, ok := strings.Cut(line, text)
		if !ok {
			continue
		}
		if strings.TrimLeft(before, "│ ") == "" {
			return r, len([]rune(before))
		}
	}
	t.Fatalf("no row starts with %q\n%s", text, term.Snapshot())
	return 0, 0
}

// TestCopyFlashSweepsAShortSelectionSmoothly drags across one line and
// watches the sweep that the copy on release starts. With motion none there
// is no sweep at all.
func TestCopyFlashSweepsAShortSelectionSmoothly(t *testing.T) {
	for _, run := range []struct {
		name   string
		motion string
		daemon bool
	}{
		{"standalone-full", "full", false},
		{"daemon-basic", "basic", true},
		{"standalone-none", "none", false},
	} {
		t.Run(run.name, func(t *testing.T) {
			term := startFlashClient(t, run.motion, run.daemon)
			const marker = "SWEEP-alpha-bravo-charlie-delta-echo-foxtrot-golf-hotel"
			runInShell(t, term, "clear; echo "+splitMarker(marker), marker, shellTimeout)
			row, col := echoedRow(t, term, marker)
			end := col + len(marker) - 1

			mousePress(t, term, col, row, tuitest.MouseLeft, 0)
			for c := col + 1; c <= end; c++ {
				mouseMotion(t, term, c, row, tuitest.MouseLeft, 0)
			}
			frames := sampleFlash(t, term, row, row, row, func() {
				mouseRelease(t, term, end, row, tuitest.MouseLeft, 0)
			})
			logFlash(t, frames)
			if run.motion == "none" {
				for _, f := range frames {
					if f.lit > 0 {
						t.Fatalf("with motion none the copy drew a sweep at %v", f.at)
					}
				}
				return
			}
			checkSmoothSweep(t, frames, col, end)
		})
	}
}

var wallLine = regexp.MustCompile(`WALL-(\d+)-END`)

func oldestWall(s tuitest.Screen) int {
	oldest := -1
	for _, m := range wallLine.FindAllStringSubmatch(s.Text(), -1) {
		if n, err := strconv.Atoi(m[1]); err == nil && (oldest < 0 || n < oldest) {
			oldest = n
		}
	}
	return oldest
}

// TestCopyFlashSweepsASelectionIntoScrollback drags from the bottom of a pane
// full of history up past its top edge, so the view scrolls back while the
// selection grows, and watches the sweep that the copy on release starts.
//
// The lines are much shorter than the pane. The sweep used to be sized to
// whole rows, so it spent most of its run crossing the empty right side of
// the pane and was on the text for a fifth of it.
func TestCopyFlashSweepsASelectionIntoScrollback(t *testing.T) {
	for _, daemon := range []bool{false, true} {
		t.Run(map[bool]string{false: "standalone", true: "daemon"}[daemon], func(t *testing.T) {
			term := startFlashClient(t, "full", daemon)
			fillScrollback(t, term, "WALL", 200)
			s := term.Screen()
			_, rows := s.Size()
			top, bottom := -1, -1
			for r := range rows {
				if wallLine.MatchString(s.Line(r)) {
					if top < 0 {
						top = r
					}
					bottom = r
				}
			}
			if top < 1 || bottom-top < 10 {
				t.Fatalf("the pane shows too little history\n%s", term.Snapshot())
			}
			before := oldestWall(s)
			line := s.Line(bottom)
			col := len([]rune(line[:strings.Index(line, "WALL-")]))

			mousePress(t, term, col, bottom, tuitest.MouseLeft, 0)
			for r := bottom - 1; r >= top; r-- {
				mouseMotion(t, term, col, r, tuitest.MouseLeft, 0)
			}
			mouseMotion(t, term, col, top-1, tuitest.MouseLeft, 0)
			if err := term.WaitFor(func(s tuitest.Screen) bool {
				n := oldestWall(s)
				return n >= 0 && n < before-10
			}, uiTimeout); err != nil {
				t.Fatalf("the view never scrolled back past WALL-%d: %v\n%s", before, err, term.Snapshot())
			}

			mid := (top + bottom) / 2
			frames := sampleFlash(t, term, top, bottom, mid, func() {
				mouseRelease(t, term, col, top-1, tuitest.MouseLeft, 0)
			})
			logFlash(t, frames)
			midLine := term.Screen().Line(mid)
			loc := wallLine.FindStringIndex(midLine)
			if loc == nil {
				t.Fatalf("row %d holds no WALL line\n%s", mid, term.Snapshot())
			}
			checkSmoothSweep(t, frames, len([]rune(midLine[:loc[0]])), len([]rune(midLine[:loc[1]]))-1)
		})
	}
}

const flashThreadText = copyParagraph + "\n\n```go\nfunc retry(n int) error {\n    for i := 0; i < n; i++ {\n        if err := call(); err == nil {\n            return nil\n        }\n    }\n    return errTimeout\n}\n```\n\nFixed: the backoff stops at a quarter of the deadline."

func flashThreadSpan(t *testing.T, s tuitest.Screen, row int, prefix string) (int, int) {
	t.Helper()
	line := []rune(s.Line(row))
	at := strings.Index(string(line), prefix)
	if at < 0 {
		t.Fatalf("row %d does not hold %q: %q", row, prefix, string(line))
	}
	start := len([]rune(string(line)[:at]))
	rest := strings.TrimRight(string(line[start:]), " ")
	words := strings.Split(rest, " ")
	text := ""
	for _, w := range words {
		next := w
		if text != "" {
			next = text + " " + w
		}
		if !strings.Contains(flashThreadText, next) {
			break
		}
		text = next
	}
	return start, start + len([]rune(text)) - 1
}

func startFlashThread(t *testing.T, flash bool) (string, *tuitest.Terminal) {
	t.Helper()
	extra := fmt.Sprintf("\n[appearance]\nmotion = \"full\"\n\n[appearance.selection]\nflash = %t\nflash_ms = %d\nflash_style = \"horizontal\"\nflash_color = \"#ffffff\"\n",
		flash, flashTestMs)
	return openTextThreadTuned(t, flashThreadText, extra, func(o *startOpts) { o.animations = true; recordFlash(t, o) },
		"gave up after the third", "func retry(", "Fixed: the backoff")
}

// TestCopyFlashSweepsInTheAgentsView copies text in the agents view's
// thread the three ways it copies, and watches the sweep each copy starts:
//
//   - copy mode: ctrl+b [, a search, V over the paragraph's rows, and y;
//   - a mouse selection across one line, which copies on release;
//   - a click on a code block's copy, which sweeps the block's box.
//
// Each one has to be the pane's sweep: many frames, no stall, the light
// moving one way and on the copied cells for most of the run. With the sweep
// turned off the code block's copy draws none. The pictures are the frame
// before each copy and the frame half way through its sweep.
//
// How this could pass wrongly, written down first:
//   - A selection or a search hit could look like the sweep. A cell must
//     be brighter than it was both before the copy and after the sweep.
//     A search hit in another row cannot hide the light on this row.
//   - The light could land somewhere other than the copied text, such as
//     the rows copy mode had on screen before it ended. checkSmoothSweep
//     holds the light on the reference row to the text's columns.
//
// Negative control: on main none of the three copies starts a sweep, and
// each run fails at "no frame showed the sweep".
func TestCopyFlashSweepsInTheAgentsView(t *testing.T) {
	t.Run("copy-mode-y", func(t *testing.T) {
		_, term := startFlashThread(t, true)
		sendKeys(t, term, tuitest.Ctrl('b'), "[")
		waitText(t, term, "copy mode", "Copy mode. v selects")
		sendKeys(t, term, "/")
		if err := term.Type("gave up after the third"); err != nil {
			t.Fatal(err)
		}
		sendKeys(t, term, tuitest.Enter)
		waitText(t, term, "the search", "/gave up after the third (")
		s := term.Screen()
		r0, r1 := threadRowWith(s, "gave up after the third"), threadRowWith(s, "from the server.")
		if r0 < 0 || r1 < r0 {
			t.Fatalf("the paragraph's rows: %d %d\n%s", r0, r1, term.Snapshot())
		}
		keys := []any{"V"}
		for range r1 - r0 {
			keys = append(keys, "j")
		}
		lo, hi := flashThreadSpan(t, s, r1, "never ran")
		ground := s.Cell(hi, r1).Bg
		sendKeys(t, term, keys...)
		waitUntil(t, "the selection on the paragraph's last row", uiTimeout, func() (bool, string) {
			return term.Screen().Cell(hi, r1).Bg != ground, term.Snapshot()
		})
		saveScreenPNG(t, term.Screen(), "copy-mode-before")
		frames, mid := sampleFlashMid(t, term, r0, r1, r1, func() { sendKeys(t, term, "y") })
		saveScreenPNG(t, mid, "copy-mode-mid")
		logFlash(t, frames)
		checkSmoothSweep(t, frames, lo, hi)
	})

	t.Run("mouse-selection", func(t *testing.T) {
		_, term := startFlashThread(t, true)
		s := term.Screen()
		row := threadRowWith(s, "Fixed: the backoff")
		lo, hi := flashThreadSpan(t, s, row, "Fixed: the backoff")
		saveScreenPNG(t, s, "mouse-before")
		mousePress(t, term, lo, row, tuitest.MouseLeft, 0)
		for c := lo + 1; c <= hi; c++ {
			mouseMotion(t, term, c, row, tuitest.MouseLeft, 0)
		}
		frames, mid := sampleFlashMid(t, term, row, row, row, func() {
			mouseRelease(t, term, hi, row, tuitest.MouseLeft, 0)
		})
		saveScreenPNG(t, mid, "mouse-mid")
		logFlash(t, frames)
		checkSmoothSweep(t, frames, lo, hi)
	})

	codeCopy := func(t *testing.T, term *tuitest.Terminal, name string) ([]flashFrame, int, int) {
		t.Helper()
		s := term.Screen()
		head := threadRowWith(s, "func retry(") - 1
		last := threadRowWith(s, "return errTimeout") + 2
		at := strings.Index(s.Line(head), "copy")
		if head < 0 || at < 0 {
			t.Fatalf("the Go block's header has no copy: %q\n%s", s.Line(head), term.Snapshot())
		}
		col := len([]rune(s.Line(head)[:at]))
		cols, _ := s.Size()
		panel := s.Cell(col, head).Bg
		lo, hi := col, col
		for lo > 0 && s.Cell(lo-1, head).Bg == panel {
			lo--
		}
		for hi+1 < cols && s.Cell(hi+1, head).Bg == panel {
			hi++
		}
		saveScreenPNG(t, s, name+"-before")
		frames, mid := sampleFlashMid(t, term, head, last, head, func() {
			for _, a := range []tuitest.MouseAction{tuitest.MousePress, tuitest.MouseRelease} {
				if err := term.SendMouse(tuitest.MouseEvent{Col: col + 1, Row: head, Button: tuitest.MouseLeft, Action: a}); err != nil {
					t.Fatal(err)
				}
			}
		})
		saveScreenPNG(t, mid, name+"-mid")
		logFlash(t, frames)
		return frames, lo, hi
	}

	t.Run("code-block", func(t *testing.T) {
		_, term := startFlashThread(t, true)
		frames, lo, hi := codeCopy(t, term, "code")
		waitText(t, term, "the copy count", "Copied 8 lines.")
		checkSmoothSweep(t, frames, lo, hi)
	})

	t.Run("code-block-flash-off", func(t *testing.T) {
		_, term := startFlashThread(t, false)
		frames, _, _ := codeCopy(t, term, "code-off")
		waitText(t, term, "the copy count", "Copied 8 lines.")
		for _, f := range frames {
			if f.lit > 0 {
				t.Fatalf("with flash off the copy drew a sweep at %v", f.at)
			}
		}
	})
}
