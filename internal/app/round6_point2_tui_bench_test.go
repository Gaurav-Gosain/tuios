package app

import (
	"fmt"
	"os"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
)

func r6MedianMs(durs []time.Duration) float64 {
	cp := append([]time.Duration(nil), durs...)
	sort.Slice(cp, func(i, j int) bool { return cp[i] < cp[j] })
	return float64(cp[len(cp)/2].Microseconds()) / 1000.0
}

func r6PctMs(durs []time.Duration, pct int) float64 {
	cp := append([]time.Duration(nil), durs...)
	sort.Slice(cp, func(i, j int) bool { return cp[i] < cp[j] })
	idx := (len(cp)*pct + 99) / 100
	if idx >= len(cp) {
		idx = len(cp) - 1
	}
	return float64(cp[idx].Microseconds()) / 1000.0
}

func TestRound6Point2TUIBaseline(t *testing.T) {
	if os.Getenv("GUIOS2_BENCH6") != "1" {
		t.Skip("set GUIOS2_BENCH6=1 to run Round 6 Point 2 TUI baseline")
	}

	t.Run("tui-key-1pane-160x48", func(t *testing.T) {
		m := keystrokeOS(t, 1, 160, 48)
		sink := newFrameSink(160, 48)
		m.Windows[0].MarkContentDirty()
		sink.emit(string(m.composeView()))
		focused := m.Windows[0]
		const N = 60
		durs := make([]time.Duration, 0, N)
		runtime.GC()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		for i := range N {
			t0 := time.Now()
			focused.LockIO()
			_, _ = focused.Terminal.Write(fmt.Appendf(nil, "\x1b[2;3H%c", 'a'+byte(i%26)))
			focused.UnlockIO()
			focused.MarkContentDirty()
			_ = sink.emit(string(m.composeView()))
			durs = append(durs, time.Since(t0))
		}
		runtime.ReadMemStats(&after)
		t.Logf("tui_key_1pane_160x48: med=%.3fms p95=%.3fms p99=%.3fms alloc=%.1fKB/key",
			r6MedianMs(durs), r6PctMs(durs, 95), r6PctMs(durs, 99),
			float64(after.TotalAlloc-before.TotalAlloc)/1024/N)
	})

	t.Run("tui-scroll-100k-lines", func(t *testing.T) {
		m := keystrokeOS(t, 1, 160, 48)
		w := m.Windows[0]
		w.SetScrollbackMaxLines(100000)
		var sb strings.Builder
		sb.Grow(100000 * 88)
		for i := 1; i <= 100000; i++ {
			fmt.Fprintf(&sb, "\x1b[36m%06d\x1b[0m \x1b[32mINFO\x1b[0m worker-%02d GET /api/v2/tiles/%d/%d.png status=200 dur=%dms\r\n",
				i, i%16, i%512, i%64, (i*7)%43)
		}
		payload := []byte(sb.String())
		tIngest := time.Now()
		w.LockIO()
		_, _ = w.Terminal.Write(payload)
		w.UnlockIO()
		ingestMs := float64(time.Since(tIngest).Microseconds()) / 1000.0
		sink := newFrameSink(160, 48)
		w.MarkContentDirty()
		sink.emit(string(m.composeView()))

		const steps = 60
		durs := make([]time.Duration, 0, steps)
		runtime.GC()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		for i := range steps {
			t0 := time.Now()
			w.ScrollbackOffset = (i + 1) * 5
			w.MarkContentDirty()
			_ = sink.emit(string(m.composeView()))
			durs = append(durs, time.Since(t0))
		}
		runtime.ReadMemStats(&after)
		t.Logf("tui_scroll_100k: ingest=%.1fms scroll_med=%.3fms p95=%.3fms p99=%.3fms alloc=%.1fKB/frame sbLen=%d",
			ingestMs, r6MedianMs(durs), r6PctMs(durs, 95), r6PctMs(durs, 99),
			float64(after.TotalAlloc-before.TotalAlloc)/1024/steps, w.Terminal.ScrollbackLen())
	})

	runMulti := func(t *testing.T, label string, n, cols, rows int) {
		m := keystrokeOS(t, n, cols, rows)
		sink := newFrameSink(cols, rows)
		for _, w := range m.Windows {
			w.MarkContentDirty()
		}
		sink.emit(string(m.composeView()))

		const keyN = 40
		keyDurs := make([]time.Duration, 0, keyN)
		for i := range keyN {
			t0 := time.Now()
			m.Windows[0].LockIO()
			_, _ = m.Windows[0].Terminal.Write(fmt.Appendf(nil, "\x1b[2;3H%c", 'a'+byte(i%26)))
			m.Windows[0].UnlockIO()
			m.Windows[0].MarkContentDirty()
			_ = sink.emit(string(m.composeView()))
			keyDurs = append(keyDurs, time.Since(t0))
		}

		const busyN = 40
		busyDurs := make([]time.Duration, 0, busyN)
		runtime.GC()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		for step := range busyN {
			t0 := time.Now()
			for idx, w := range m.Windows {
				w.LockIO()
				_, _ = w.Terminal.Write(fmt.Appendf(nil, "\x1b[36m%04d\x1b[0m pane=%02d step=%03d \x1b[33mcompile\x1b[0m ok\r\n", step, idx+1, step))
				w.UnlockIO()
				w.MarkContentDirty()
			}
			_ = sink.emit(string(m.composeView()))
			busyDurs = append(busyDurs, time.Since(t0))
		}
		runtime.ReadMemStats(&after)
		t.Logf("tui_%s: key_med=%.3fms key_p95=%.3fms | all_busy_med=%.3fms p95=%.3fms p99=%.3fms alloc=%.1fKB/frame",
			label, r6MedianMs(keyDurs), r6PctMs(keyDurs, 95),
			r6MedianMs(busyDurs), r6PctMs(busyDurs, 95), r6PctMs(busyDurs, 99),
			float64(after.TotalAlloc-before.TotalAlloc)/1024/busyN)
	}

	t.Run("tui-12-busy-panes-160x48", func(t *testing.T) {
		runMulti(t, "12panes_160x48", 12, 160, 48)
	})

	t.Run("tui-4k-1pane-240x70", func(t *testing.T) {
		runMulti(t, "4k_1pane_240x70", 1, 240, 70)
	})

	t.Run("tui-4k-12panes-240x70", func(t *testing.T) {
		runMulti(t, "4k_12panes_240x70", 12, 240, 70)
	})
}
