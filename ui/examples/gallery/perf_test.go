package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	bt "charm.land/bubbletea/v2"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/examples/gallery/app"
	uitea "tuios.dev/ui/tea"
)

type opMetric struct {
	AvgUS  float64 `json:"avg_us"`
	MaxUS  float64 `json:"max_us"`
	Allocs float64 `json:"allocs"`
}

type ptyMetric struct {
	FirstFrameMS      float64 `json:"first_frame_ms"`
	Bytes0to1s        int     `json:"bytes_0_1s"`
	IdleBytesPerSec   float64 `json:"idle_bytes_per_sec"`
	IdleWakeupsPerSec float64 `json:"idle_wakeups_per_sec"`
	IdleCPUMS         float64 `json:"idle_cpu_ms"`
	MouseBytesPerSec  float64 `json:"mouse_bytes_per_sec"`
}

type pageReport struct {
	Page             string    `json:"page"`
	Cols             int       `json:"cols"`
	Rows             int       `json:"rows"`
	MouseMove        opMetric  `json:"mouse_move"`
	MouseMoveNoop    opMetric  `json:"mouse_move_noop"`
	Key              opMetric  `json:"key"`
	Wheel            opMetric  `json:"wheel"`
	IdleTick         opMetric  `json:"idle_tick"`
	SimWakeupsPerSec float64   `json:"sim_wakeups_per_sec"`
	SimWakeups0to1s  int       `json:"sim_wakeups_0_1s"`
	PTY              ptyMetric `json:"pty"`
}

func perfSizes() [][2]int {
	if s := os.Getenv("UI_PERF_SIZES"); s != "" {
		var out [][2]int
		for _, part := range strings.Split(s, ",") {
			p := strings.Split(strings.TrimSpace(part), "x")
			if len(p) != 2 {
				continue
			}
			w, err1 := strconv.Atoi(p[0])
			h, err2 := strconv.Atoi(p[1])
			if err1 == nil && err2 == nil && w > 0 && h > 0 {
				out = append(out, [2]int{w, h})
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return [][2]int{{200, 60}, {100, 30}}
}

func perfPages() []string {
	all := app.PageNames()
	filter := os.Getenv("UI_PERF_PAGES")
	if filter == "" {
		return all
	}
	want := make(map[string]bool)
	for _, p := range strings.Split(filter, ",") {
		want[strings.TrimSpace(p)] = true
	}
	var out []string
	for _, p := range all {
		if want[p] {
			out = append(out, p)
		}
	}
	return out
}

func warmModel(page string, w, h int) *app.Model {
	m := app.New(w, h)
	m.Open(page)
	m.Update(bt.WindowSizeMsg{Width: w, Height: h})
	f := m.Frame()
	base := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	for step := range 5 {
		f.Begin(base.Add(time.Duration(step) * 500 * time.Millisecond))
		m.Draw(f)
		f.End()
	}
	m.Update(bt.MouseMotionMsg{X: 1, Y: 1})
	_ = m.View()
	return m
}

func measureOp(runs int, fn func(i int)) opMetric {
	for i := range 5 {
		fn(i)
	}
	var total time.Duration
	var worst time.Duration
	for i := range runs {
		t0 := time.Now()
		fn(i)
		d := time.Since(t0)
		total += d
		if d > worst {
			worst = d
		}
	}
	idx := 0
	allocs := testing.AllocsPerRun(runs, func() {
		fn(idx)
		idx++
	})
	return opMetric{
		AvgUS:  float64(total.Nanoseconds()) / float64(runs) / 1000.0,
		MaxUS:  float64(worst.Nanoseconds()) / 1000.0,
		Allocs: allocs,
	}
}

func measureSimIdle(page string, w, h int) (wake0to1 int, wakePerSec float64, tickMetric opMetric) {
	m := app.New(w, h)
	m.Open(page)
	m.Update(bt.WindowSizeMsg{Width: w, Height: h})
	f := m.Frame()
	t0 := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	f.Begin(t0)
	m.Draw(f)
	at, _, ok := f.End()

	end1 := t0.Add(time.Second)
	end11 := t0.Add(11 * time.Second)
	wakeSteady := 0
	var steadyTickTimes []time.Time
	cur := t0
	for ok && at.Before(end11) {
		if !at.After(cur) {
			at = cur.Add(time.Second / 60)
		}
		cur = at
		f.Begin(cur)
		m.Draw(f)
		at, _, ok = f.End()
		if cur.Before(end1) {
			wake0to1++
		} else {
			wakeSteady++
			if len(steadyTickTimes) < 40 {
				steadyTickTimes = append(steadyTickTimes, cur)
			}
		}
	}
	wakePerSec = float64(wakeSteady) / 10.0

	if wakeSteady > 0 {
		m2 := app.New(w, h)
		m2.Open(page)
		host := uitea.NewHost(w, h, app.Fitted(0, 0))
		tickAt := t0
		_ = host.Draw(tickAt, m2.Draw)
		for tickAt.Before(end1) {
			at, _, ok := host.Frame.Clock.End()
			if !ok {
				break
			}
			if !at.After(tickAt) {
				at = tickAt.Add(time.Second / 60)
			}
			tickAt = at
			_ = host.Draw(tickAt, m2.Draw)
		}
		stepDur := time.Duration(float64(time.Second) / max(wakePerSec, 1))
		if stepDur < time.Second/60 {
			stepDur = time.Second / 60
		}
		tickMetric = measureOp(30, func(i int) {
			tickAt = tickAt.Add(stepDur)
			_ = host.Draw(tickAt, m2.Draw)
			_ = host.View()
		})
	}
	return wake0to1, wakePerSec, tickMetric
}

func buildGalleryBin(t *testing.T) string {
	t.Helper()
	if b := os.Getenv("UI_PERF_BIN"); b != "" {
		return b
	}
	bin := filepath.Join(t.TempDir(), "gallery")
	cmd := exec.Command("go", "build", "-o", bin, ".")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("build gallery: %v\n%s", err, string(out))
	}
	return bin
}

func runPTY(t *testing.T, bin, page string, cols, rows int, idleSec, mouseSec float64) ptyMetric {
	t.Helper()
	proto := os.Getenv("UI_PERF_PROTO")
	if proto == "" {
		proto = "kitty"
	}
	cmd := exec.Command(
		"python3", "perf_pty.py",
		"--bin", bin,
		"--proto", proto,
		"--page", page,
		"--cols", strconv.Itoa(cols),
		"--rows", strconv.Itoa(rows),
		"--settle", "1.0",
		"--idle", fmt.Sprintf("%.2f", idleSec),
		"--mouse", fmt.Sprintf("%.2f", mouseSec),
		"--json",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("pty.py %s %dx%d: %v\n%s", page, cols, rows, err, string(out))
	}
	var pm ptyMetric
	if err := json.Unmarshal(bytes.TrimSpace(out), &pm); err != nil {
		t.Fatalf("parse pty.py output for %s: %v\n%s", page, err, string(out))
	}
	return pm
}

func TestGalleryPerf(t *testing.T) {
	if os.Getenv("UI_PERF") == "" {
		t.Skip("set UI_PERF=1 to run gallery performance measurements")
	}
	skipPTY := os.Getenv("UI_PERF_SKIP_PTY") != ""
	idleSec := 10.0
	if s := os.Getenv("UI_PERF_IDLE_SEC"); s != "" {
		if v, err := strconv.ParseFloat(s, 64); err == nil && v > 0 {
			idleSec = v
		}
	}
	mouseSec := 2.0
	if s := os.Getenv("UI_PERF_MOUSE_SEC"); s != "" {
		if v, err := strconv.ParseFloat(s, 64); err == nil && v >= 0 {
			mouseSec = v
		}
	}

	var bin string
	if !skipPTY {
		bin = buildGalleryBin(t)
	}

	pages := perfPages()
	sizes := perfSizes()
	reports := make([]pageReport, 0, len(pages)*len(sizes))

	for _, sz := range sizes {
		w, h := sz[0], sz[1]
		for _, page := range pages {
			runtime.GC()

			mMove := warmModel(page, w, h)
			mouseMove := measureOp(60, func(i int) {
				x := 2 + (19+i*7)%max(w-4, 1)
				y := 3 + (5+i*3)%max(h-6, 1)
				_, _ = mMove.Update(bt.MouseMotionMsg{X: x, Y: y})
				_ = mMove.View()
			})

			mNoop := warmModel(page, w, h)
			mNoop.Update(bt.MouseMotionMsg{X: 0, Y: 1})
			mouseNoop := measureOp(60, func(i int) {
				x := i % 2
				_, _ = mNoop.Update(bt.MouseMotionMsg{X: x, Y: 1})
				_ = mNoop.View()
			})

			mKey := warmModel(page, w, h)
			keyMetric := measureOp(40, func(i int) {
				code := bt.KeyDown
				if i%2 == 1 {
					code = bt.KeyUp
				}
				_, _ = mKey.Update(bt.KeyPressMsg{Code: code})
				_ = mKey.View()
			})

			mWheel := warmModel(page, w, h)
			wheelMetric := measureOp(40, func(i int) {
				btn := bt.MouseWheelDown
				if i%2 == 1 {
					btn = bt.MouseWheelUp
				}
				_, _ = mWheel.Update(bt.MouseWheelMsg{X: w / 2, Y: h / 2, Button: btn})
				_ = mWheel.View()
			})

			w01, wSec, tickMetric := measureSimIdle(page, w, h)

			var pm ptyMetric
			if !skipPTY {
				pm = runPTY(t, bin, page, w, h, idleSec, mouseSec)
			}

			rep := pageReport{
				Page:             page,
				Cols:             w,
				Rows:             h,
				MouseMove:        mouseMove,
				MouseMoveNoop:    mouseNoop,
				Key:              keyMetric,
				Wheel:            wheelMetric,
				IdleTick:         tickMetric,
				SimWakeupsPerSec: wSec,
				SimWakeups0to1s:  w01,
				PTY:              pm,
			}
			reports = append(reports, rep)
			t.Logf("%-12s %3dx%-2d move=%6.1fus(max=%6.1f,a=%3.0f) noop=%5.1fus(a=%2.0f) key=%6.1fus(a=%3.0f) whl=%6.1fus(a=%3.0f) tick=%6.1fus(a=%3.0f) wake=%.2f/s first=%5.1fms idle=%7.0fB/s cpu=%5.1fms mB/s=%7.0f",
				page, w, h,
				mouseMove.AvgUS, mouseMove.MaxUS, mouseMove.Allocs,
				mouseNoop.AvgUS, mouseNoop.Allocs,
				keyMetric.AvgUS, keyMetric.Allocs,
				wheelMetric.AvgUS, wheelMetric.Allocs,
				tickMetric.AvgUS, tickMetric.Allocs,
				wSec,
				pm.FirstFrameMS, pm.IdleBytesPerSec, pm.IdleCPUMS, pm.MouseBytesPerSec,
			)
		}
	}

	if outPath := os.Getenv("UI_PERF_JSON"); outPath != "" {
		data, err := json.MarshalIndent(reports, "", "  ")
		if err != nil {
			t.Fatalf("marshal json: %v", err)
		}
		if err := os.WriteFile(outPath, data, 0o600); err != nil {
			t.Fatalf("write json: %v", err)
		}
	}
}

func hashFrame(f *ui.Frame) string {
	h := sha256.New()
	var tmp [32]byte
	binary.LittleEndian.PutUint32(tmp[0:4], uint32(f.Buf.W))
	binary.LittleEndian.PutUint32(tmp[4:8], uint32(f.Buf.H))
	h.Write(tmp[:8])
	for y := range f.Buf.H {
		for _, c := range f.Buf.Row(y) {
			st := f.Buf.Tab.StyleOf(c.Style)
			binary.LittleEndian.PutUint32(tmp[0:4], c.Rune)
			tmp[4] = c.Width
			tmp[5] = c.Flags
			binary.LittleEndian.PutUint32(tmp[6:10], uint32(st.Fg))
			binary.LittleEndian.PutUint32(tmp[10:14], uint32(st.Bg))
			tmp[14] = uint8(st.Attrs)
			tmp[15] = uint8(st.Underline)
			h.Write(tmp[:16])
			if c.Flags&cell.FlagCluster != 0 {
				cl := f.Buf.Tab.ClusterOf(c.Rune)
				binary.LittleEndian.PutUint32(tmp[0:4], uint32(len(cl)))
				h.Write(tmp[:4])
				h.Write([]byte(cl))
			}
			if st.Link != 0 {
				lk := f.Buf.Tab.LinkOf(st.Link)
				h.Write([]byte(lk.URI))
				h.Write([]byte{0})
				h.Write([]byte(lk.ID))
				h.Write([]byte{0})
			}
		}
	}
	cx, cy, cok := f.CursorAt()
	cs := f.CursorStyleAt()
	if cok {
		tmp[0] = 1
	} else {
		tmp[0] = 0
	}
	binary.LittleEndian.PutUint32(tmp[1:5], uint32(cx))
	binary.LittleEndian.PutUint32(tmp[5:9], uint32(cy))
	tmp[9] = uint8(cs.Shape)
	tmp[10] = uint8(cs.Blink)
	h.Write(tmp[:11])
	return hex.EncodeToString(h.Sum(nil))
}

func TestGalleryPixelParity(t *testing.T) {
	savePath := os.Getenv("UI_PARITY_SAVE")
	checkPath := os.Getenv("UI_PARITY_CHECK")
	if savePath == "" && checkPath == "" {
		t.Skip("set UI_PARITY_SAVE or UI_PARITY_CHECK to snapshot or compare cell buffers")
	}

	got := make(map[string]string)
	sizes := [][2]int{{200, 60}, {100, 30}}
	themes := app.ThemeNames()
	pages := app.PageNames()

	for _, sz := range sizes {
		w, h := sz[0], sz[1]
		for pi, page := range pages {
			for ti, th := range themes {
				for di, d := range app.Depths {
					m := app.New(w, h)
					m.Show(pi, ti, di)
					f := m.Frame()
					f.HostCursor = false
					f.Begin(app.ShotTime)
					m.Draw(f)
					f.End()
					key := fmt.Sprintf("%s/%dx%d/%s/%s/init", page, w, h, th, d)
					got[key] = hashFrame(f)
				}
			}
			m := app.New(w, h)
			m.Show(pi, 0, 0)
			f := m.Frame()
			f.HostCursor = false
			f.Begin(app.ShotTime)
			m.Draw(f)
			f.End()
			u := m.UI()
			u.Update(ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: w / 2, Y: h / 2, Action: ui.Motion}})
			f.Begin(app.ShotTime)
			m.Draw(f)
			f.End()
			if page != "home" {
				key := fmt.Sprintf("%s/%dx%d/dark/truecolor/after_move", page, w, h)
				got[key] = hashFrame(f)
			}
			u.Update(ui.Event{Kind: ui.KeyEvent, Key: "down"})
			f.Begin(app.ShotTime)
			m.Draw(f)
			f.End()
			if page != "home" {
				key := fmt.Sprintf("%s/%dx%d/dark/truecolor/after_key", page, w, h)
				got[key] = hashFrame(f)
			}
		}
	}

	if savePath != "" {
		data, err := json.MarshalIndent(got, "", "  ")
		if err != nil {
			t.Fatalf("marshal parity: %v", err)
		}
		if err := os.WriteFile(savePath, data, 0o600); err != nil {
			t.Fatalf("write parity: %v", err)
		}
		t.Logf("saved %d frame hashes to %s", len(got), savePath)
		return
	}

	data, err := os.ReadFile(checkPath)
	if err != nil {
		t.Fatalf("read parity: %v", err)
	}
	var want map[string]string
	if err := json.Unmarshal(data, &want); err != nil {
		t.Fatalf("unmarshal parity: %v", err)
	}
	mismatches := 0
	for k, wv := range want {
		gv, ok := got[k]
		if !ok {
			t.Errorf("missing key %s", k)
			mismatches++
			continue
		}
		if gv != wv {
			t.Errorf("cell buffer mismatch for %s: got %s want %s", k, gv, wv)
			mismatches++
			if mismatches >= 20 {
				t.Fatalf("too many mismatches, stopping")
			}
		}
	}
	if mismatches == 0 {
		t.Logf("all %d frames match pixel for pixel", len(want))
	}
}
