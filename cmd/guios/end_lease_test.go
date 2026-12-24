package main

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"
)

func TestSplitGridMinimum(t *testing.T) {
	for _, box := range []ui.Rect{{}, {W: 308, H: 460}} {
		cols, rows := splitGrid(box, 20, 22, false)
		if cols < shownPaneCols || rows != 22 {
			t.Fatalf("split at %v gave %dx%d, want at least %d columns", box, cols, rows, shownPaneCols)
		}
	}
}

func TestSettledResize(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		isolateLeaseClock(t)
		var r paneResize
		var got [][4]int
		ask := func(cols int) {
			r.request([4]int{cols, 28, 8, 18}, func(c, h, w, y int) error {
				got = append(got, [4]int{c, h, w, y})
				return nil
			})
		}
		ask(1)
		time.Sleep(2 * leaseSettle)
		holdLeases(3 * leaseSettle)
		ask(68)
		time.Sleep(2 * leaseSettle)
		ask(31)
		time.Sleep(leaseSettle / 2)
		ask(14)
		time.Sleep(2 * leaseSettle)
		ask(1)
		time.Sleep(2 * leaseSettle)
		synctest.Wait()
		if len(got) != 1 || got[0] != ([4]int{14, 28, 8, 18}) {
			t.Fatalf("shell sizes %v", got)
		}
	})
}

func TestResizeAcrossSidebarThreshold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		isolateLeaseClock(t)
		var r paneResize
		var got []int
		send := func(cols, _, _, _ int) error { got = append(got, cols); return nil }
		holdWindowResize()
		r.request([4]int{45, 32, 8, 18}, send)
		time.Sleep(motionLayout.Duration)
		r.request([4]int{46, 32, 8, 18}, send)
		time.Sleep(2 * leaseSettle)
		synctest.Wait()
		if len(got) != 1 || got[0] != 46 {
			t.Fatalf("shell widths %v", got)
		}
	})
}

func isolateLeaseClock(t *testing.T) {
	leaseHold.Lock()
	previous := leaseHold.until
	leaseHold.until = time.Time{}
	leaseHold.Unlock()
	t.Cleanup(func() {
		leaseHold.Lock()
		leaseHold.until = previous
		leaseHold.Unlock()
	})
}
