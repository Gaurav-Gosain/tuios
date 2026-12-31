package terminal

import (
	"testing"
	"testing/synctest"

	"tuios.dev/vt"
	"tuios.dev/vt/snapshot"
)

func TestHistoryFlagsBeforeFirstRow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := &Window{Terminal: vt.NewWithScrollback(16, 3, 8)}
		defer w.Terminal.Close()
		w.Terminal.SetScrollbackBase(12)
		w.NoteDaemonHistory(0, 0, true)
		reads := 0
		w.SetHistorySource(func(int64, int) (*snapshot.HistoryPage, error) {
			reads++
			return &snapshot.HistoryPage{}, nil
		})
		for range 3 {
			_ = w.ScrollbackLine(-1)
			_, _ = w.ScrollbackSoftWrapped(-1)
			_ = w.ScrollbackPadded(-1)
			synctest.Wait()
		}
		if reads != 0 {
			t.Errorf("got %d reads before the first row", reads)
		}
	})
}
