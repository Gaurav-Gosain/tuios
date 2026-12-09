package tuie2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/perf"
	"github.com/Gaurav-Gosain/tuitest"
)

const (
	interactQuiet   = 120 * time.Millisecond
	interactSession = "ix"
)

type interactClock struct {
	mu       sync.Mutex
	tail     []byte
	frames   int
	bytes    int64
	lastOut  int64
	lastEnd  int64
	firstEnd int64
	armed    bool
	pred     func(tuitest.Screen) bool
	hitAt    int64
	hit      chan struct{}
	screen   func() tuitest.Screen
}

func (c *interactClock) Write(p []byte) (int, error) {
	now := time.Now().UnixNano()
	c.mu.Lock()
	c.bytes += int64(len(p))
	c.lastOut = now
	data := make([]byte, 0, len(c.tail)+len(p))
	data = append(append(data, c.tail...), p...)
	n := bytes.Count(data, frameSyncEndSeq)
	c.tail = append(c.tail[:0], data[len(data)-min(len(data), len(frameSyncEndSeq)-1):]...)
	var pred func(tuitest.Screen) bool
	if n > 0 {
		c.frames += n
		c.lastEnd = now
		if c.armed && c.firstEnd == 0 {
			c.firstEnd = now
		}
		pred = c.pred
	}
	screen := c.screen
	c.mu.Unlock()
	if pred != nil && screen != nil && pred(screen()) {
		c.mu.Lock()
		if c.pred != nil {
			c.pred = nil
			c.hitAt = now
			close(c.hit)
		}
		c.mu.Unlock()
	}
	return len(p), nil
}

func (c *interactClock) waitQuiet(gap, limit time.Duration) bool {
	deadline := time.Now().Add(limit)
	for {
		c.mu.Lock()
		last := c.lastOut
		c.mu.Unlock()
		left := gap - time.Duration(time.Now().UnixNano()-last)
		if left <= 0 {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		<-time.After(left)
	}
}

type interactMark struct {
	frames int
	bytes  int64
}

func (c *interactClock) arm(pred func(tuitest.Screen) bool) (interactMark, chan struct{}) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.armed, c.firstEnd, c.hitAt = true, 0, 0
	c.pred = pred
	c.hit = make(chan struct{})
	return interactMark{c.frames, c.bytes}, c.hit
}

type interactSample struct {
	Shown  time.Duration `json:"shown_ns"`
	First  time.Duration `json:"first_ns"`
	Settle time.Duration `json:"settle_ns"`
	Frames int           `json:"frames"`
	Bytes  int64         `json:"bytes"`
	Client time.Duration `json:"client_cpu_ns"`
	Daemon time.Duration `json:"daemon_cpu_ns"`
}

func (c *interactClock) disarm(m interactMark, t0 int64) interactSample {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.armed, c.pred = false, nil
	s := interactSample{Frames: c.frames - m.frames, Bytes: c.bytes - m.bytes}
	if c.hitAt != 0 {
		s.Shown = time.Duration(c.hitAt - t0)
	}
	if c.firstEnd != 0 {
		s.First = time.Duration(c.firstEnd - t0)
	}
	if c.lastEnd > t0 {
		s.Settle = time.Duration(c.lastEnd - t0)
	}
	return s
}

func cpuNS(pid int) time.Duration {
	if pid <= 0 {
		return 0
	}
	dir := fmt.Sprintf("/proc/%d/task", pid)
	tasks, err := os.ReadDir(dir)
	if err != nil {
		return psCPU(pid)
	}
	var sum int64
	for _, e := range tasks {
		b, err := os.ReadFile(filepath.Join(dir, e.Name(), "schedstat"))
		if err != nil {
			continue
		}
		f, _, _ := strings.Cut(string(b), " ")
		n, _ := strconv.ParseInt(f, 10, 64)
		sum += n
	}
	return time.Duration(sum)
}

func psCPU(pid int) time.Duration {
	out, err := exec.Command("ps", "-o", "cputime=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return 0
	}
	var secs float64
	for part := range strings.SplitSeq(strings.TrimSpace(string(out)), ":") {
		v, _ := strconv.ParseFloat(part, 64)
		secs = secs*60 + v
	}
	return time.Duration(secs * float64(time.Second))
}

type interactRig struct {
	t      *testing.T
	term   *tuitest.Terminal
	base   string
	clock  *interactClock
	client int
	daemon int
	ids    []string
	addr   string
}

func newInteractRig(t *testing.T, panes int, cfg string, env ...string) *interactRig {
	t.Helper()
	base := t.TempDir()
	killDaemon(t, base)
	writeConfig(t, base, cfg)
	if out, err := tuiosCLI(t, base, "new", interactSession, "--detach"); err != nil {
		t.Fatalf("create the session: %v: %s", err, out)
	}
	r := &interactRig{t: t, base: base, clock: &interactClock{}}
	args := []string{"attach", interactSession}
	if os.Getenv("TUIOS_PERF_PPROF") != "" {
		r.addr = fmt.Sprintf("127.0.0.1:%d", freePort(t))
		args = append(args, "--pprof", r.addr)
	}
	r.term = startIn(t, base, startOpts{
		cols: perfCols, rows: perfRows,
		args:       args,
		env:        append(append(perfEnvVars(), "COLORTERM=truecolor"), env...),
		out:        r.clock,
		animations: true,
		noChecks:   true,
	})
	r.clock.mu.Lock()
	r.clock.screen = r.term.Screen
	r.clock.mu.Unlock()
	if panes > 0 {
		if err := r.term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) >= 1 }, bootTimeout); err != nil {
			t.Fatalf("the client never attached: %v\n%s", err, r.term.Snapshot())
		}
	}
	r.ids = windowIDs(t, base, interactSession)
	for len(r.ids) < panes {
		newWindowIn(t, base, interactSession)
		r.ids = windowIDs(t, base, interactSession)
	}
	if panes > 0 {
		waitWindowCount(t, r.term, panes, "the bench opens its panes")
	}
	r.client = r.term.Pid()
	if raw, err := os.ReadFile(filepath.Join(base, "XDG_RUNTIME_DIR", "tuios", "tuios.sock.pid")); err == nil {
		r.daemon, _ = strconv.Atoi(strings.TrimSpace(string(raw)))
	}
	if panes > 0 && daemonClientMode(base) != "window_management" {
		leaveTerminalMode(t, r.term)
	}
	if err := r.term.WaitFor(ixHasNot("Window created"), soakTimeout); err != nil {
		t.Fatalf("the notice of the new window never left: %v\n%s", err, r.term.Snapshot())
	}
	r.quiet()
	r.profile()
	return r
}

func (r *interactRig) profile() {
	dir := os.Getenv("TUIOS_PERF_PPROF")
	if dir == "" || r.addr == "" {
		return
	}
	secs, err := strconv.Atoi(os.Getenv("TUIOS_PERF_PPROF_SECS"))
	if err != nil || secs <= 0 {
		secs = 20
	}
	done := make(chan struct{})
	name := strings.NewReplacer("/", "_", "TestPerfInteract_", "").Replace(r.t.Name())
	go func() {
		defer close(done)
		client := &http.Client{Timeout: time.Duration(secs+15) * time.Second}
		resp, err := client.Get(fmt.Sprintf("http://%s/debug/pprof/profile?seconds=%d", r.addr, secs))
		if err != nil {
			r.t.Logf("profile: %v", err)
			return
		}
		defer func() { _ = resp.Body.Close() }()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			r.t.Logf("profile: %v", err)
			return
		}
		_ = os.MkdirAll(dir, 0o755)
		_ = os.WriteFile(filepath.Join(dir, name+".pprof"), body, 0o644)
	}()
	r.t.Cleanup(func() { <-done })
}

func (r *interactRig) cost(do func()) interactSample {
	r.t.Helper()
	r.quiet()
	mark, _ := r.clock.arm(nil)
	c0, d0 := cpuNS(r.client), cpuNS(r.daemon)
	t0 := time.Now().UnixNano()
	do()
	<-time.After(interactQuiet / 2)
	r.quiet()
	s := r.clock.disarm(mark, t0)
	s.Client, s.Daemon = cpuNS(r.client)-c0, cpuNS(r.daemon)-d0
	s.Shown = s.First
	return s
}

func (r *interactRig) quiet() {
	r.t.Helper()
	if !r.clock.waitQuiet(interactQuiet, uiTimeout) {
		r.t.Fatalf("the client drew for %s with no input: something animates at idle\n%s", uiTimeout, r.term.Snapshot())
	}
}

func (r *interactRig) snap(name string) {
	dir := os.Getenv("TUIOS_PERF_OUT")
	if dir == "" {
		return
	}
	_ = os.MkdirAll(dir, 0o755)
	name = strings.ReplaceAll(name, "/", "_")
	_ = os.WriteFile(filepath.Join(dir, name+".txt"), []byte(r.term.Snapshot()), 0o644)
	_ = os.WriteFile(filepath.Join(dir, name+".ansi"), []byte(r.term.SnapshotStyled()), 0o644)
}

func ixAnyFrame(tuitest.Screen) bool { return true }

func (r *interactRig) event(do func(), shown func(tuitest.Screen) bool) interactSample {
	r.t.Helper()
	r.quiet()
	if shown == nil {
		before := r.term.Screen().Text()
		shown = func(s tuitest.Screen) bool { return s.Text() != before }
	}
	mark, hit := r.clock.arm(shown)
	c0, d0 := cpuNS(r.client), cpuNS(r.daemon)
	t0 := time.Now().UnixNano()
	do()
	select {
	case <-hit:
	case <-time.After(uiTimeout):
		r.t.Fatalf("the effect of the input never showed\n%s", r.term.Snapshot())
	}
	r.quiet()
	s := r.clock.disarm(mark, t0)
	s.Client, s.Daemon = cpuNS(r.client)-c0, cpuNS(r.daemon)-d0
	return s
}

func (r *interactRig) busyEvent(do func(), shown func(tuitest.Screen) bool) interactSample {
	r.t.Helper()
	mark, hit := r.clock.arm(shown)
	t0 := time.Now().UnixNano()
	do()
	select {
	case <-hit:
	case <-time.After(uiTimeout):
		r.t.Fatalf("the effect of the input never showed\n%s", r.term.Snapshot())
	}
	s := r.clock.disarm(mark, t0)
	return interactSample{Shown: s.Shown, First: s.First}
}

func (r *interactRig) keys(keys ...any) func() {
	return func() {
		if err := r.term.SendKeys(keys...); err != nil {
			r.t.Fatalf("send %q: %v", keys, err)
		}
	}
}

func (r *interactRig) mouse(col, row int, button tuitest.MouseButton, action tuitest.MouseAction, mods tuitest.KeyMods) func() {
	return func() {
		ev := tuitest.MouseEvent{Col: col, Row: row, Button: button, Action: action, Mods: mods}
		if err := r.term.SendMouse(ev); err != nil {
			r.t.Fatalf("mouse at (%d,%d): %v", col, row, err)
		}
	}
}

func ixHas(text string) func(tuitest.Screen) bool {
	return func(s tuitest.Screen) bool { return strings.Contains(s.Text(), text) }
}

func ixHasNot(text string) func(tuitest.Screen) bool {
	return func(s tuitest.Screen) bool { return !strings.Contains(s.Text(), text) }
}

type interactReport struct {
	Case       string           `json:"case"`
	N          int              `json:"n"`
	Shown      perf.Stats       `json:"shown"`
	First      perf.Stats       `json:"first"`
	Settle     perf.Stats       `json:"settle"`
	Client     perf.Stats       `json:"client_cpu"`
	Daemon     perf.Stats       `json:"daemon_cpu"`
	ClientMean time.Duration    `json:"client_cpu_mean_ns"`
	DaemonMean time.Duration    `json:"daemon_cpu_mean_ns"`
	Frames     float64          `json:"frames_per_event"`
	KB         float64          `json:"kb_per_event"`
	PerSec     bool             `json:"per_second,omitempty"`
	Samples    []interactSample `json:"samples"`
}

func ixSummarize(name string, samples []interactSample) interactReport {
	r := interactReport{Case: name, N: len(samples), Samples: samples}
	var shown, first, settle, client, daemon perf.Dist
	for _, s := range samples {
		shown, first, settle = append(shown, s.Shown), append(first, s.First), append(settle, s.Settle)
		client, daemon = append(client, s.Client), append(daemon, s.Daemon)
		r.Frames += float64(s.Frames)
		r.KB += float64(s.Bytes) / 1024
		r.ClientMean += s.Client
		r.DaemonMean += s.Daemon
	}
	if len(samples) > 0 {
		r.ClientMean /= time.Duration(len(samples))
		r.DaemonMean /= time.Duration(len(samples))
		r.Frames /= float64(len(samples))
		r.KB /= float64(len(samples))
	}
	r.Shown, r.First, r.Settle = shown.Stats(), first.Stats(), settle.Stats()
	r.Client, r.Daemon = client.Stats(), daemon.Stats()
	return r
}

func ixMS(d time.Duration) string { return fmt.Sprintf("%.2f", float64(d)/1e6) }

func (r interactReport) line() string {
	if r.PerSec {
		return fmt.Sprintf("PERF interact/%s: a second: %.1f frames  %.1f KB  cpu client %s daemon %s ms",
			r.Case, r.Frames, r.KB, ixMS(r.ClientMean), ixMS(r.DaemonMean))
	}
	return fmt.Sprintf("PERF interact/%s: n=%d  shown p50 %s p95 %s max %s ms  settle p50 %s p95 %s ms  %.1f frames %.1f KB an event  cpu client mean %s p95 %s daemon mean %s p95 %s ms",
		r.Case, r.N, ixMS(r.Shown.P50), ixMS(r.Shown.P95), ixMS(r.Shown.Max), ixMS(r.Settle.P50), ixMS(r.Settle.P95),
		r.Frames, r.KB, ixMS(r.ClientMean), ixMS(r.Client.P95), ixMS(r.DaemonMean), ixMS(r.Daemon.P95))
}

func (r *interactRig) steady(secs int) []interactSample {
	var out []interactSample
	for range secs {
		r.clock.mu.Lock()
		f0, b0 := r.clock.frames, r.clock.bytes
		r.clock.mu.Unlock()
		c0, d0 := cpuNS(r.client), cpuNS(r.daemon)
		t0 := time.Now()
		<-time.After(time.Second)
		scale := float64(time.Second) / float64(time.Since(t0))
		r.clock.mu.Lock()
		f1, b1 := r.clock.frames, r.clock.bytes
		r.clock.mu.Unlock()
		out = append(out, interactSample{
			Frames: int(float64(f1-f0)*scale + 0.5),
			Bytes:  int64(float64(b1-b0) * scale),
			Client: time.Duration(float64(cpuNS(r.client)-c0) * scale),
			Daemon: time.Duration(float64(cpuNS(r.daemon)-d0) * scale),
		})
	}
	return out
}

type interactCase struct {
	name   string
	perSec bool
	run    func(t *testing.T) map[string][]interactSample
}

const interactTiled = "[startup]\ntiled = true\n"

func ixOne(name string, s []interactSample) map[string][]interactSample {
	return map[string][]interactSample{name: s}
}

func interactN() int {
	if n, err := strconv.Atoi(os.Getenv("TUIOS_PERF_N")); err == nil && n > 0 {
		return n
	}
	return 30
}

func (r *interactRig) fill(pane int, lines int) {
	r.t.Helper()
	mark := fmt.Sprintf("FILLED%d", pane)
	cmd := fmt.Sprintf("seq 1 %d; echo FILL''ED%d\n", lines, pane)
	if err := paneSend(r.base, interactSession, r.ids[pane], cmd); err != nil {
		r.t.Fatalf("fill the pane: %v", err)
	}
	if err := r.term.WaitForText(mark, shellTimeout); err != nil {
		r.t.Fatalf("the pane never filled: %v\n%s", err, r.term.Snapshot())
	}
}

func (r *interactRig) rects(n int) []winRect {
	r.t.Helper()
	rects := waitForSettledGeometryIn(r.t, r.base, interactSession, n)
	slices.SortFunc(rects, func(a, b winRect) int {
		if a.X != b.X {
			return a.X - b.X
		}
		return a.Y - b.Y
	})
	return rects
}

func interactCases() []interactCase {
	n := interactN()
	toggle := func(name string, panes int, cfg string, open []any, shownOpen func(tuitest.Screen) bool, closeKeys []any, shownClosed func(tuitest.Screen) bool) interactCase {
		return interactCase{name: name, run: func(t *testing.T) map[string][]interactSample {
			r := newInteractRig(t, panes, cfg)
			var opened, closed []interactSample
			for i := range n {
				opened = append(opened, r.event(r.keys(open...), shownOpen))
				if i == 0 {
					r.snap(name + "-open")
				}
				closed = append(closed, r.event(r.keys(closeKeys...), shownClosed))
			}
			return map[string][]interactSample{name + "/open": opened, name + "/close": closed}
		}}
	}
	return []interactCase{
		{name: "idle", perSec: true, run: func(t *testing.T) map[string][]interactSample {
			r := newInteractRig(t, 3, interactTiled)
			<-time.After(4 * time.Second)
			r.snap("idle")
			return ixOne("idle", r.steady(5))
		}},
		{name: "type", run: func(t *testing.T) map[string][]interactSample {
			r := newInteractRig(t, 3, interactTiled)
			ixFocusPane(t, r, 0)
			enterTerminalMode(t, r.term)
			r.quiet()
			var out []interactSample
			for i := range 2 * n {
				out = append(out, r.event(r.keys(string(rune('a'+i%26))), nil))
			}
			r.snap("type")
			return ixOne("type", out)
		}},
		{name: "type-flood", run: func(t *testing.T) map[string][]interactSample {
			r := newInteractRig(t, 3, interactTiled)
			ixFocusPane(t, r, 0)
			if err := paneSend(r.base, interactSession, r.ids[1], floodCmd+"\n"); err != nil {
				t.Fatalf("start the flood: %v", err)
			}
			if err := r.term.WaitForText("tuiosflood", shellTimeout); err != nil {
				t.Fatalf("the flood never started: %v\n%s", err, r.term.Snapshot())
			}
			enterTerminalMode(t, r.term)
			line := "#Q"
			r.keys(line)()
			if err := r.term.WaitForText(line, uiTimeout); err != nil {
				t.Fatalf("the marker never echoed: %v\n%s", err, r.term.Snapshot())
			}
			var out []interactSample
			for i := range 2 * n {
				line += string(rune('a' + i%26))
				<-time.After(typingGap)
				out = append(out, r.busyEvent(r.keys(line[len(line)-1:]), ixHas(line)))
			}
			r.snap("type-flood")
			busy := r.steady(3)
			return map[string][]interactSample{"type-flood": out, "type-flood/second": busy}
		}},
		{name: "wheel", run: func(t *testing.T) map[string][]interactSample {
			r := newInteractRig(t, 3, interactTiled)
			r.fill(0, 4000)
			ixFocusPane(t, r, 0)
			rc := r.rects(3)[0]
			col, row := rc.X+rc.Width/2, rc.Y+rc.Height/2
			var up, burst []interactSample
			for range n {
				up = append(up, r.event(r.mouse(col, row, tuitest.MouseWheelUp, tuitest.MousePress, 0), nil))
			}
			r.snap("wheel")
			for i := range n {
				button := tuitest.MouseWheelUp
				if i%2 == 1 {
					button = tuitest.MouseWheelDown
				}
				burst = append(burst, r.event(func() {
					for range 20 {
						r.mouse(col, row, button, tuitest.MousePress, 0)()
					}
				}, nil))
			}
			return map[string][]interactSample{"wheel/notch": up, "wheel/burst20": burst}
		}},
		{name: "scroll-keys", run: func(t *testing.T) map[string][]interactSample {
			r := newInteractRig(t, 3, interactTiled)
			r.fill(0, 4000)
			ixFocusPane(t, r, 0)
			enterTerminalMode(t, r.term)
			var out []interactSample
			for i := range n {
				key := tuitest.Mod(tuitest.PageUp, tuitest.ModShift)
				if i%4 >= 2 {
					key = tuitest.Mod(tuitest.PageDown, tuitest.ModShift)
				}
				out = append(out, r.event(r.keys(key), nil))
			}
			r.snap("scroll-keys")
			return ixOne("scroll-keys/page", out)
		}},
		{name: "resize-host", run: func(t *testing.T) map[string][]interactSample {
			r := newInteractRig(t, 3, interactTiled)
			r.fill(0, 400)
			var out []interactSample
			for i := range n {
				cols, rows := perfCols-20, perfRows-6
				if i%2 == 1 {
					cols, rows = perfCols, perfRows
				}
				out = append(out, r.event(func() {
					if err := r.term.Resize(cols, rows); err != nil {
						t.Fatalf("resize: %v", err)
					}
				}, func(s tuitest.Screen) bool {
					c, rw := s.Size()
					return c == cols && rw == rows && dockWorkspace(s) == 1
				}))
			}
			return ixOne("resize/host", out)
		}},
		{name: "resize-split", run: func(t *testing.T) map[string][]interactSample {
			r := newInteractRig(t, 3, interactTiled)
			r.fill(0, 400)
			var key, drag []interactSample
			for i := range n {
				k := ">"
				if i%2 == 1 {
					k = "<"
				}
				key = append(key, r.event(r.keys(k), nil))
			}
			r.snap("resize-split-key")
			rc := r.rects(3)[0]
			div, row := rc.X+rc.Width, rc.Y+rc.Height/2
			for _, c := range []int{div - 1, div} {
				r.mouse(c, row, tuitest.MouseLeft, tuitest.MousePress, 0)()
				moved := false
				before := r.term.Screen().Text()
				for i := 1; i <= n/2; i++ {
					s := r.event(r.mouse(c-i, row, tuitest.MouseLeft, tuitest.MouseDrag, 0), ixAnyFrame)
					drag = append(drag, s)
				}
				moved = r.term.Screen().Text() != before
				for i := n/2 - 1; i >= 0; i-- {
					drag = append(drag, r.event(r.mouse(c-i, row, tuitest.MouseLeft, tuitest.MouseDrag, 0), ixAnyFrame))
				}
				r.mouse(c, row, tuitest.MouseLeft, tuitest.MouseRelease, 0)()
				if moved {
					break
				}
				drag = drag[:0]
			}
			if len(drag) == 0 {
				t.Errorf("no drag of the divider at column %d moved it\n%s", div, r.term.Snapshot())
			}
			return map[string][]interactSample{"resize/split-key": key, "resize/split-drag": drag}
		}},
		toggle("palette", 3, interactTiled, []any{tuitest.Ctrl('p')}, ixHas(paletteTitle), []any{tuitest.Esc}, ixHasNot(paletteTitle)),
		toggle("settings", 3, interactTiled, []any{","}, nil, []any{tuitest.Esc}, nil),
		toggle("help", 3, interactTiled, []any{"?"}, ixHas(helpTitle), []any{tuitest.Esc}, ixHasNot(helpTitle)),
		toggle("agents-view", 3, interactTiled, []any{tuitest.Ctrl('b'), "i"}, ixHas("needs you"), []any{"q"}, ixHasNot("needs you")),
		toggle("which-key", 3, interactTiled, []any{tuitest.Ctrl('b')}, nil, []any{tuitest.Esc}, nil),
		toggle("rail", 3, interactTiled, []any{tuitest.Ctrl('b'), "b"}, nil, []any{tuitest.Ctrl('b'), "b"}, nil),
		toggle("tiling", 3, interactTiled, []any{"t"}, nil, []any{"t"}, nil),
		{name: "workspace", run: func(t *testing.T) map[string][]interactSample {
			r := newInteractRig(t, 3, interactTiled)
			r.fill(0, 400)
			var out []interactSample
			for i := range n {
				ws := 2 - i%2
				out = append(out, r.event(r.keys(tuitest.Alt(strconv.Itoa(ws))), func(s tuitest.Screen) bool { return dockWorkspace(s) == ws }))
			}
			return ixOne("workspace/switch", out)
		}},
		{name: "session", run: func(t *testing.T) map[string][]interactSample {
			r := newInteractRig(t, 3, interactTiled)
			if out, err := tuiosCLI(t, r.base, "new", "other", "--detach"); err != nil {
				t.Fatalf("create the second session: %v: %s", err, out)
			}
			newWindowIn(t, r.base, "other")
			r.quiet()
			var out []interactSample
			for range n {
				out = append(out, r.event(r.keys(tuitest.Ctrl('b'), ")"), nil))
			}
			r.snap("session")
			return ixOne("session/switch", out)
		}},
		{name: "focus", run: func(t *testing.T) map[string][]interactSample {
			r := newInteractRig(t, 3, interactTiled)
			var out []interactSample
			for range n {
				out = append(out, r.event(r.keys(tuitest.Tab), ixAnyFrame))
			}
			return ixOne("focus/next", out)
		}},
		{name: "window", run: func(t *testing.T) map[string][]interactSample {
			r := newInteractRig(t, 2, interactTiled)
			var opened, closed []interactSample
			for range n / 2 {
				opened = append(opened, r.event(r.keys("n"), func(s tuitest.Screen) bool { return countWindows(s) == 3 }))
				closed = append(closed, r.event(r.keys("x"), func(s tuitest.Screen) bool { return countWindows(s) == 2 }))
			}
			return map[string][]interactSample{"window/open": opened, "window/close": closed}
		}},
		{name: "float-drag", run: func(t *testing.T) map[string][]interactSample {
			r := newInteractRig(t, 2, "[startup]\ntiled = false\n")
			ixFocusPane(t, r, 1)
			r.fill(1, 400)
			var rc winRect
			for _, w := range r.rects(2) {
				if w.ID == r.ids[1] {
					rc = w
				}
			}
			col, row := rc.X+rc.Width/2, rc.Y
			var out []interactSample
			r.mouse(col, row, tuitest.MouseLeft, tuitest.MousePress, 0)()
			for i := 1; i <= n; i++ {
				out = append(out, r.event(r.mouse(col+i, row+i/3, tuitest.MouseLeft, tuitest.MouseDrag, 0), nil))
			}
			r.snap("float-drag")
			r.mouse(col+n, row+n/3, tuitest.MouseLeft, tuitest.MouseRelease, 0)()
			return ixOne("float/drag", out)
		}},
		{name: "tile-drag", run: func(t *testing.T) map[string][]interactSample {
			r := newInteractRig(t, 3, interactTiled)
			r.fill(0, 400)
			rc := r.rects(3)[2]
			col, row := rc.X+rc.Width/2, rc.Y
			var out []interactSample
			r.mouse(col, row, tuitest.MouseLeft, tuitest.MousePress, 0)()
			for i := 1; i <= n; i++ {
				out = append(out, r.event(r.mouse(col-i, row+i/3, tuitest.MouseLeft, tuitest.MouseDrag, 0), nil))
			}
			r.snap("tile-drag")
			r.mouse(col-n, row+n/3, tuitest.MouseLeft, tuitest.MouseRelease, 0)()
			return ixOne("tile/title-drag", out)
		}},
		{name: "hover", run: func(t *testing.T) map[string][]interactSample {
			r := newInteractRig(t, 3, interactTiled)
			r.fill(0, 400)
			r.keys(tuitest.Ctrl('b'), "b")()
			r.quiet()
			r.snap("hover")
			move := func(col, row int) interactSample {
				return r.cost(r.mouse(col, row, tuitest.MouseNone, tuitest.MouseMove, 0))
			}
			var pane, dock, rail, title []interactSample
			for i := range n {
				pane = append(pane, move(60+i, 10+i%20))
				dock = append(dock, move(2+i*3, perfRows-1))
				rail = append(rail, move(3+i%12, 3+i%30))
				title = append(title, move(40+i*2, 0))
			}
			return map[string][]interactSample{"hover/pane": pane, "hover/dock": dock, "hover/rail": rail, "hover/title-bar": title}
		}},
		{name: "copy-mode", run: func(t *testing.T) map[string][]interactSample {
			r := newInteractRig(t, 3, interactTiled)
			r.fill(0, 4000)
			ixFocusPane(t, r, 0)
			r.keys(tuitest.Ctrl('b'), "[")()
			r.quiet()
			r.snap("copy-mode")
			var move, page []interactSample
			for i := range n {
				k := "k"
				if i%8 >= 4 {
					k = "j"
				}
				move = append(move, r.event(r.keys(k), ixAnyFrame))
			}
			for i := range n {
				k := tuitest.Ctrl('u')
				if i%8 >= 4 {
					k = tuitest.Ctrl('d')
				}
				page = append(page, r.event(r.keys(k), nil))
			}
			return map[string][]interactSample{"copy-mode/line": move, "copy-mode/half-page": page}
		}},
		{name: "hold", perSec: true, run: func(t *testing.T) map[string][]interactSample {
			r := newInteractRig(t, 3, interactTiled)
			r.fill(0, 400)
			rc := r.rects(3)[2]
			col, row := rc.X+rc.Width/2, rc.Y
			r.mouse(col, row, tuitest.MouseLeft, tuitest.MousePress, 0)()
			r.mouse(col-6, row+4, tuitest.MouseLeft, tuitest.MouseDrag, 0)()
			<-time.After(500 * time.Millisecond)
			r.snap("hold-drag")
			drag := r.steady(4)
			r.mouse(col-6, row+4, tuitest.MouseLeft, tuitest.MouseRelease, 0)()
			r.quiet()
			rc = r.rects(3)[0]
			div, mid := rc.X+rc.Width, rc.Y+rc.Height/2
			r.mouse(div, mid, tuitest.MouseLeft, tuitest.MousePress, 0)()
			r.mouse(div-3, mid, tuitest.MouseLeft, tuitest.MouseDrag, 0)()
			<-time.After(500 * time.Millisecond)
			resize := r.steady(4)
			r.mouse(div-3, mid, tuitest.MouseLeft, tuitest.MouseRelease, 0)()
			r.quiet()
			r.keys(tuitest.Ctrl('b'))()
			<-time.After(300 * time.Millisecond)
			prefix := r.steady(2)
			r.snap("hold-prefix")
			r.keys(tuitest.Esc)()
			return map[string][]interactSample{"hold/title-drag still": drag, "hold/divider-drag still": resize, "hold/prefix key": prefix}
		}},
		{name: "shimmer", perSec: true, run: func(t *testing.T) map[string][]interactSample {
			r := newInteractRig(t, 3, interactTiled)
			if out, err := tuiosCLI(t, r.base, "set-agent-state", "working", "--harness", "claude-code", "-s", interactSession, "-w", r.ids[1]); err != nil {
				t.Fatalf("set-agent-state: %v\n%s", err, out)
			}
			r.keys(tuitest.Ctrl('b'), "b")()
			<-time.After(2 * time.Second)
			r.snap("shimmer")
			return ixOne("shimmer/working-row", r.steady(5))
		}},
	}
}

func ixFocusPane(t *testing.T, r *interactRig, pane int) {
	t.Helper()
	if out, err := tuiosCLI(t, r.base, "focus-window", r.ids[pane], "-s", interactSession); err != nil {
		t.Fatalf("focus the pane: %v\n%s", err, out)
	}
	r.quiet()
}

func TestPerfInteract(t *testing.T) {
	requireReal(t, "perf or external program, env-gated")
	perfGate(t)
	words := strings.Split(os.Getenv("TUIOS_PERF_CASES"), ",")
	var reports []interactReport
	for _, ic := range interactCases() {
		pick := os.Getenv("TUIOS_PERF_CASES") == ""
		for _, w := range words {
			if w != "" && strings.Contains(ic.name, w) {
				pick = true
			}
		}
		if !pick {
			continue
		}
		t.Run(ic.name, func(t *testing.T) {
			got := ic.run(t)
			names := make([]string, 0, len(got))
			for name := range got {
				names = append(names, name)
			}
			slices.Sort(names)
			for _, name := range names {
				rep := ixSummarize(name, got[name])
				rep.PerSec = ic.perSec || strings.HasSuffix(name, "/second")
				t.Log(rep.line())
				reports = append(reports, rep)
			}
		})
	}
	dir := os.Getenv("TUIOS_PERF_OUT")
	if dir == "" {
		return
	}
	_ = os.MkdirAll(dir, 0o755)
	b, _ := json.Marshal(reports)
	_ = os.WriteFile(filepath.Join(dir, "interact.json"), b, 0o644)
	_ = os.WriteFile(filepath.Join(dir, "ranking.md"), []byte(interactRanking(reports)), 0o644)
}

func interactRanking(reports []interactReport) string {
	var events, steady []interactReport
	for _, r := range reports {
		if r.PerSec {
			steady = append(steady, r)
		} else {
			events = append(events, r)
		}
	}
	slices.SortFunc(events, func(a, b interactReport) int { return int(b.Shown.P95 - a.Shown.P95) })
	var b strings.Builder
	b.WriteString("| case | n | shown p50 | shown p95 | settle p95 | frames | KB | client cpu mean | client cpu p95 | daemon cpu mean |\n|---|---|---|---|---|---|---|---|---|---|\n")
	for _, r := range events {
		fmt.Fprintf(&b, "| %s | %d | %s | %s | %s | %.1f | %.1f | %s | %s | %s |\n", r.Case, r.N,
			ixMS(r.Shown.P50), ixMS(r.Shown.P95), ixMS(r.Settle.P95), r.Frames, r.KB, ixMS(r.ClientMean), ixMS(r.Client.P95), ixMS(r.DaemonMean))
	}
	b.WriteString("\n| steady case | frames a second | KB a second | client cpu ms a second | daemon cpu ms a second |\n|---|---|---|---|---|\n")
	for _, r := range steady {
		fmt.Fprintf(&b, "| %s | %.1f | %.1f | %s | %s |\n", r.Case, r.Frames, r.KB, ixMS(r.ClientMean), ixMS(r.DaemonMean))
	}
	return b.String()
}
