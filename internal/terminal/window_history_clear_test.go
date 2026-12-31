package terminal

import (
	"strings"
	"testing"
	"testing/synctest"

	"tuios.dev/vt"
	"tuios.dev/vt/snapshot"
)

func TestHistoryClearAndPrintTogether(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src := vt.NewWithScrollback(16, 3, 500)
		defer src.Close()
		if _, ok := src.ScrollbackBase(); !ok {
			t.Skip("the terminal does not number history")
		}
		_, _ = src.Write([]byte(strings.Repeat("old\r\n", 40)))
		w := &Window{Terminal: vt.NewWithScrollback(16, 3, 8)}
		defer w.Terminal.Close()
		state := snapshot.Capture(src, 16, 3, 8, 0)
		if err := snapshot.Apply(w.Terminal, state); err != nil {
			t.Fatal(err)
		}
		w.NoteDaemonHistory(state.ScrollbackBase, state.ScrollbackEpoch, true)
		w.SetHistorySource(func(before int64, limit int) (*snapshot.HistoryPage, error) {
			page, finish := snapshot.CaptureHistoryPage(src, before, limit)
			finish()
			return page, nil
		})
		_ = w.ScrollbackLine(4)
		synctest.Wait()
		if got := w.ScrollbackLine(4).String(); got != "old" {
			t.Fatalf("the original page has %q", got)
		}
		data := []byte("\x1b[3J" + strings.Repeat("new\r\n", 40))
		_, _ = src.Write(data)
		_, _ = w.Terminal.Write(data)
		_ = w.ScrollbackLine(4)
		synctest.Wait()
		first, top := w.RowNumbersSync()
		if got := w.ScrollbackLine(4).String(); first != 38 || top != 78 || got != "new" {
			t.Errorf("got %q in [%d,%d), want new in [38,78)", got, first, top)
		}
	})
}
