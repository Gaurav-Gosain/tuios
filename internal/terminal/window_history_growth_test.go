package terminal

import (
	"fmt"
	"strings"
	"testing"
	"testing/synctest"

	"tuios.dev/vt"
	"tuios.dev/vt/snapshot"
)

func TestGrowingHistoryPage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src := vt.NewWithScrollback(16, 3, 500)
		defer src.Close()
		if _, ok := src.ScrollbackBase(); !ok {
			t.Skip("the terminal does not number history")
		}
		w := &Window{Terminal: vt.NewWithScrollback(16, 3, 8)}
		defer w.Terminal.Close()
		rows := func(start int) string {
			var b strings.Builder
			for i := start; i < start+10; i++ {
				fmt.Fprintf(&b, "same\r\n%s界%02d\r\n", strings.Repeat("x", 15), i)
			}
			return b.String()
		}
		_, _ = src.Write([]byte(rows(0)))
		state := snapshot.Capture(src, 16, 3, 8, 0)
		if err := snapshot.Apply(w.Terminal, state); err != nil {
			t.Fatal(err)
		}
		w.NoteDaemonHistory(state.ScrollbackBase, state.ScrollbackEpoch, true)
		reads := 0
		w.SetHistorySource(func(before int64, limit int) (*snapshot.HistoryPage, error) {
			reads++
			page, finish := snapshot.CaptureHistoryPage(src, before, limit)
			finish()
			return page, nil
		})
		_ = w.ScrollbackLine(5)
		synctest.Wait()
		_, _ = w.Terminal.Write([]byte(rows(10)))
		for range 6 {
			_ = w.ScrollbackLine(32)
			synctest.Wait()
		}
		if reads != 2 {
			t.Errorf("the source paused: got %d reads, want 2", reads)
		}
		_, _ = src.Write([]byte(rows(10)))
		state = snapshot.Capture(src, 16, 3, 8, 0)
		if err := snapshot.Apply(w.Terminal, state); err != nil {
			t.Fatal(err)
		}
		w.NoteDaemonHistory(state.ScrollbackBase, state.ScrollbackEpoch, true)
		_ = w.ScrollbackLine(32)
		synctest.Wait()
		for i := range src.ScrollbackLen() {
			got, want := w.ScrollbackLine(i), src.ScrollbackLine(i)
			if got == nil || got.String() != want.String() {
				t.Fatalf("row %d: got %q, want %q", i, got.String(), want.String())
			}
			wrap, ok := w.ScrollbackSoftWrapped(i)
			if want, _ := src.ScrollbackSoftWrapped(i); !ok || wrap != want || w.ScrollbackPadded(i) != src.ScrollbackPadded(i) {
				t.Fatalf("row %d has different wrap or padding flags", i)
			}
		}
		synctest.Wait()
		if reads != 3 || w.UnreadHistory() != 0 {
			t.Errorf("got %d reads and %d missing rows, want 3 and 0", reads, w.UnreadHistory())
		}
	})
}
