package terminal

import (
	"errors"
	"strings"
	"testing"
	"testing/synctest"

	"tuios.dev/vt"
	"tuios.dev/vt/snapshot"
)

func TestHistoryAfterReplacement(t *testing.T) {
	changes := []string{"unchanged", "snapshot", "snapshotError", "snapshotNil", "clear", "resize", "resume", "cached", "error", "nil"}
	for _, change := range changes {
		t.Run(change, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				src := vt.NewWithScrollback(16, 3, 500)
				defer src.Close()
				if _, ok := src.ScrollbackBase(); !ok {
					t.Skip("the terminal does not number history")
				}
				w := &Window{Terminal: vt.NewWithScrollback(16, 3, 8)}
				defer w.Terminal.Close()
				frame := func() {
					state := snapshot.Capture(src, src.Width(), 3, 8, 0)
					if change == "clear" {
						state.ScrollbackEpoch = 0
					}
					w.Terminal.ClearScrollback()
					if err := snapshot.Apply(w.Terminal, state); err != nil {
						t.Fatal(err)
					}
					w.NoteDaemonHistory(state.ScrollbackBase, state.ScrollbackEpoch, true)
				}
				gate := make(chan struct{})
				reads := 0
				fetch := func(before int64, limit int) (*snapshot.HistoryPage, error) {
					reads++
					page, finish := snapshot.CaptureHistoryPage(src, before, limit)
					finish()
					if reads == 1 {
						<-gate
						if change == "error" || change == "snapshotError" {
							return nil, errors.New("previous link closed")
						}
						if change == "nil" || change == "snapshotNil" {
							return nil, nil
						}
					}
					return page, nil
				}
				_, _ = src.Write([]byte(strings.Repeat("old 界 text\r\n", 40)))
				frame()
				w.SetHistorySource(fetch)
				_ = w.ScrollbackLine(1)
				synctest.Wait()
				_ = w.ScrollbackLine(1)
				if change == "cached" {
					close(gate)
					synctest.Wait()
				}
				switch change {
				case "unchanged":
				case "snapshot", "snapshotError", "snapshotNil":
					frame()
					if change == "snapshot" {
						_ = w.ScrollbackLine(1)
					}
				case "clear":
					src.ClearScrollback()
					_, _ = src.Write([]byte(strings.Repeat("fresh\r\n", 40)))
					frame()
				case "resize":
					src.Resize(6, 3)
					frame()
				default:
					src = vt.NewWithScrollback(16, 3, 500)
					defer src.Close()
					_, _ = src.Write([]byte(strings.Repeat("new 界 text\r\n", 40)))
					frame()
					w.SetHistorySource(fetch)
				}
				if change != "cached" {
					close(gate)
					synctest.Wait()
				}
				base, _ := src.ScrollbackBase()
				if first, top := w.RowNumbersSync(); first != int(base) || top != int(base)+src.ScrollbackLen() {
					t.Fatalf("got [%d,%d), want [%d,%d)", first, top, base, int(base)+src.ScrollbackLen())
				}
				_ = w.ScrollbackLine(1)
				synctest.Wait()
				if got, want := w.ScrollbackLine(1), src.ScrollbackLine(1); got == nil || got.String() != want.String() {
					t.Fatalf("row 1: got %q, want %q", got.String(), want.String())
				}
				want := 2
				if change == "unchanged" || change == "snapshot" {
					want = 1
				}
				if reads != want {
					t.Errorf("got %d reads, want %d", reads, want)
				}
			})
		})
	}
}
