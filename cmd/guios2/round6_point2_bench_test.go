//go:build linux || darwin

package main

import (
	"fmt"
	"os"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/plugins/terminal"
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/slot"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/term"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
)

func p99Ms(durs []time.Duration) float64 {
	if len(durs) == 0 {
		return 0
	}
	cp := append([]time.Duration(nil), durs...)
	sort.Slice(cp, func(i, j int) bool { return cp[i] < cp[j] })
	idx := (len(cp)*99 + 99) / 100
	if idx >= len(cp) {
		idx = len(cp) - 1
	}
	return float64(cp[idx].Microseconds()) / 1000.0
}

func make100kLines() []byte {
	var sb strings.Builder
	sb.Grow(100000 * 88)
	for i := 1; i <= 100000; i++ {
		fmt.Fprintf(&sb, "\x1b[36m%06d\x1b[0m \x1b[32mINFO\x1b[0m worker-%02d GET /api/v2/tiles/%d/%d.png status=200 dur=%dms\r\n",
			i, i%16, i%512, i%64, (i*7)%43)
	}
	return []byte(sb.String())
}

func TestRound6Point2Bench(t *testing.T) {
	if os.Getenv("GUIOS2_BENCH6") != "1" {
		t.Skip("set GUIOS2_BENCH6=1 to run Round 6 Point 2 benchmarks")
	}
	t.Cleanup(func() {
		slot.Register(slot.Terminal, nil)
		slot.Register(slot.Browser, nil)
	})

	set := settings.Default()
	lt, dt := term.Themes("", "")

	t.Run("key-to-pixel-1pane-1440x900-2x", func(t *testing.T) {
		ep := newEchoPipe()
		t.Cleanup(func() { _ = ep.Close() })
		tm, err := terminal.New(terminal.Options{
			Font: term.Font(set), Theme: lt, DarkTheme: dt, Conn: ep, Scrollback: 10 << 20,
		})
		if err != nil {
			t.Fatalf("terminal.New: %v", err)
		}
		t.Cleanup(func() { _ = tm.Close() })
		tt := ui.NewTesterWith(func() {
			theme.Apply()
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.Pane)).Children(func() {
				terminal.View(tm).Style(s.Width(s.Fill), s.Height(s.Fill))
			})
		}, 1440, 900, ui.TesterOptions{Dark: true})
		t.Cleanup(tt.Close)
		tt.SetScale(2)
		for range 4 {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
		tt.ClickAt(ui.Point{X: 200, Y: 200})
		tt.Frame()
		_, _ = ep.in.Write([]byte("user@host:~$ "))
		tt.Advance(16 * time.Millisecond)
		tt.Frame()

		const N = 60
		durs := make([]time.Duration, 0, N)
		runtime.GC()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		for i := range N {
			ch := string(byte('a' + (i % 26)))
			t0 := time.Now()
			tt.Type(ch)
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
			durs = append(durs, time.Since(t0))
		}
		runtime.ReadMemStats(&after)
		t.Logf("guios2_key_to_pixel_1pane_2x: med=%.3fms p95=%.3fms p99=%.3fms alloc=%.1fKB/key",
			medianMs(durs), p95Ms(durs), p99Ms(durs), float64(after.TotalAlloc-before.TotalAlloc)/1024/N)
	})

	t.Run("scroll-100k-lines-1440x900-2x", func(t *testing.T) {
		ep := newEchoPipe()
		t.Cleanup(func() { _ = ep.Close() })
		tm, err := terminal.New(terminal.Options{
			Font: term.Font(set), Theme: lt, DarkTheme: dt, Conn: ep, Scrollback: 32 << 20,
		})
		if err != nil {
			t.Fatalf("terminal.New: %v", err)
		}
		t.Cleanup(func() { _ = tm.Close() })
		tt := ui.NewTesterWith(func() {
			theme.Apply()
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.Pane)).Children(func() {
				terminal.View(tm).Style(s.Width(s.Fill), s.Height(s.Fill))
			})
		}, 1440, 900, ui.TesterOptions{Dark: true})
		t.Cleanup(tt.Close)
		tt.SetScale(2)
		for range 4 {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
		payload := make100kLines()
		tIngest := time.Now()
		done := make(chan struct{})
		go func() {
			defer close(done)
			for off := 0; off < len(payload); off += 32768 {
				end := min(off+32768, len(payload))
				_, _ = ep.in.Write(payload[off:end])
			}
		}()
		<-done
		for range 6 {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
		ingestMs := float64(time.Since(tIngest).Microseconds()) / 1000.0

		const steps = 60
		scrollDurs := make([]time.Duration, 0, steps)
		runtime.GC()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		for range steps {
			t0 := time.Now()
			tt.Scroll(ui.Point{X: 700, Y: 450}, 0, -240)
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
			scrollDurs = append(scrollDurs, time.Since(t0))
		}
		runtime.ReadMemStats(&after)
		jumpDurs := make([]time.Duration, 0, 20)
		for i := range 20 {
			t0 := time.Now()
			if i%2 == 0 {
				tm.ScrollToRow(0)
			} else {
				tm.ScrollToBottom()
			}
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
			jumpDurs = append(jumpDurs, time.Since(t0))
		}
		t.Logf("guios2_scroll_100k_2x: ingest=%.1fms scroll_med=%.3fms p95=%.3fms p99=%.3fms alloc=%.1fKB/frame jump_med=%.3fms p95=%.3fms",
			ingestMs, medianMs(scrollDurs), p95Ms(scrollDurs), p99Ms(scrollDurs),
			float64(after.TotalAlloc-before.TotalAlloc)/1024/steps,
			medianMs(jumpDurs), p95Ms(jumpDurs))
	})

	runMultiPane := func(t *testing.T, label string, nPanes, cols int, w, h, scale float32) {
		pipes := map[string]*echoPipe{}
		terms := map[string]*terminal.Terminal{}
		a := newApp(appOptions{
			Prefs:     testPrefs(),
			Config:    config.DefaultConfig(),
			LocalName: "This Mac",
			Quit:      func() {},
		})
		a.st.Conn.Set(store.Conn{Phase: store.Connected})
		st0, ids := makeNPanesState(nPanes, cols)
		a.st.Apply(st0)

		slot.Register(slot.Terminal, func(p slot.Pane) {
			ep := newEchoPipe()
			pipes[p.ID] = ep
			tm, err := terminal.New(terminal.Options{
				Font: term.Font(set), Theme: lt, DarkTheme: dt, Conn: ep, Scrollback: 10 << 20,
			})
			if err != nil {
				t.Fatalf("terminal.New(%s): %v", p.ID, err)
			}
			terms[p.ID] = tm
			ui.OnCleanup(func() {
				_ = tm.Close()
				_ = ep.Close()
			})
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				slot.Header(p)
				terminal.View(tm).Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill))
			})
		})

		tt := ui.NewTesterWith(func() {
			theme.Apply()
			a.View()
		}, w, h, ui.TesterOptions{Dark: true})
		defer func() {
			tt.Close()
			a.Detach()
		}()
		if scale > 1 {
			tt.SetScale(scale)
		}
		for range 5 {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
		for idx, id := range ids {
			if ep := pipes[id]; ep != nil {
				for line := range 24 {
					_, _ = fmt.Fprintf(ep.in, "\x1b[32m[%02d]\x1b[0m line %02d build ok pkg/mod%d\r\n", idx+1, line, line)
				}
			}
		}
		for range 4 {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}

		const keyN = 40
		keyDurs := make([]time.Duration, 0, keyN)
		for i := range keyN {
			t0 := time.Now()
			_, _ = pipes[ids[0]].in.Write([]byte{byte('a' + (i % 26))})
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
			keyDurs = append(keyDurs, time.Since(t0))
		}

		const busyN = 40
		busyDurs := make([]time.Duration, 0, busyN)
		runtime.GC()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		for step := range busyN {
			t0 := time.Now()
			for idx, id := range ids {
				if ep := pipes[id]; ep != nil {
					_, _ = fmt.Fprintf(ep.in, "\x1b[36m%04d\x1b[0m pane=%02d step=%03d \x1b[33mcompile\x1b[0m ok\r\n", step, idx+1, step)
				}
			}
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
			busyDurs = append(busyDurs, time.Since(t0))
		}
		runtime.ReadMemStats(&after)
		t.Logf("guios2_%s: key_med=%.3fms key_p95=%.3fms | all_busy_med=%.3fms p95=%.3fms p99=%.3fms alloc=%.1fKB/frame",
			label, medianMs(keyDurs), p95Ms(keyDurs),
			medianMs(busyDurs), p95Ms(busyDurs), p99Ms(busyDurs),
			float64(after.TotalAlloc-before.TotalAlloc)/1024/busyN)
	}

	t.Run("12-busy-panes-1440x900-2x", func(t *testing.T) {
		runMultiPane(t, "12panes_1440x900_2x", 12, 4, 1440, 900, 2)
	})

	t.Run("4k-1pane-1920x1080-2x", func(t *testing.T) {
		runMultiPane(t, "4k_1pane_3840x2160", 1, 1, 1920, 1080, 2)
	})

	t.Run("4k-12panes-1920x1080-2x", func(t *testing.T) {
		runMultiPane(t, "4k_12panes_3840x2160", 12, 4, 1920, 1080, 2)
	})

	t.Run("4k-scroll-100k-lines", func(t *testing.T) {
		ep := newEchoPipe()
		t.Cleanup(func() { _ = ep.Close() })
		tm, err := terminal.New(terminal.Options{
			Font: term.Font(set), Theme: lt, DarkTheme: dt, Conn: ep, Scrollback: 32 << 20,
		})
		if err != nil {
			t.Fatalf("terminal.New: %v", err)
		}
		t.Cleanup(func() { _ = tm.Close() })
		tt := ui.NewTesterWith(func() {
			theme.Apply()
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.Pane)).Children(func() {
				terminal.View(tm).Style(s.Width(s.Fill), s.Height(s.Fill))
			})
		}, 1920, 1080, ui.TesterOptions{Dark: true})
		t.Cleanup(tt.Close)
		tt.SetScale(2)
		for range 4 {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
		payload := make100kLines()
		done := make(chan struct{})
		go func() {
			defer close(done)
			for off := 0; off < len(payload); off += 32768 {
				end := min(off+32768, len(payload))
				_, _ = ep.in.Write(payload[off:end])
			}
		}()
		<-done
		for range 6 {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
		const steps = 40
		durs := make([]time.Duration, 0, steps)
		for range steps {
			t0 := time.Now()
			tt.Scroll(ui.Point{X: 960, Y: 540}, 0, -240)
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
			durs = append(durs, time.Since(t0))
		}
		t.Logf("guios2_4k_scroll_100k: med=%.3fms p95=%.3fms p99=%.3fms",
			medianMs(durs), p95Ms(durs), p99Ms(durs))
	})
}
