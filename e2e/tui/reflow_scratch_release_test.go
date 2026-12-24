package tuie2e

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// TestReflowScratchReleasedBySweep: a reflow borrows its buffers and gives them
// back when it ends, so a pane that was resized holds no more heap than before.
// Two daemons get the same panes, the same text and the same resizes. One
// sweeps every second, the other not within the test. Neither may keep half a
// screen of cells per pane after three resizes. Then one more resize must lay
// the text out in the same way in both.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "Reflow scratch released
// by the cleanup sweep").
func TestReflowScratchReleasedBySweep(t *testing.T) {
	const (
		panes   = 4
		width   = 200
		narrow  = 190
		height  = 60
		cellLen = 112
	)
	const fill = `PS1="$ "; awk 'BEGIN{for(i=1;i<=20000;i++) printf "%d,", i; print ""}'; echo FILL$((1+1))DONE` + "\n"
	var line strings.Builder
	for i := 1; i <= 20000; i++ {
		fmt.Fprintf(&line, "%d,", i)
	}

	type daemon struct {
		base, addr string
		ids        []string
	}
	start := func(sweepSeconds string) daemon {
		t.Helper()
		base := t.TempDir()
		killDaemon(t, base)
		t.Setenv("TUIOS_CLEANUP_SECONDS", sweepSeconds)
		addr := startDaemonWithPprof(t, base)
		if out, err := tuiosCLI(t, base, "new", "mem", "--detach"); err != nil {
			t.Fatalf("create session: %v: %s", err, out)
		}
		if out, err := tuiosCLI(t, base, "--version"); err == nil && strings.Contains(out, "[ghostty backend]") {
			t.Skip("libghostty-vt keeps no reflow buffers of tuios's to release")
		}
		for range panes - 1 {
			if out, err := tuiosCLI(t, base, "new-window", "-s", "mem"); err != nil {
				t.Fatalf("new-window: %v: %s", err, out)
			}
		}
		return daemon{base: base, addr: addr, ids: windowIDs(t, base, "mem")}
	}
	resize := func(d daemon, w int) {
		t.Helper()
		for _, id := range d.ids {
			params := fmt.Sprintf(`{"session":"mem","window":%q,"width":%d,"height":%d}`, id, w, height)
			if out, err := tuiosCLI(t, d.base, "call", "resize", params); err != nil {
				t.Fatalf("resize %s to %dx%d: %v: %s", id, w, height, err, out)
			}
		}
	}
	capture := func(d daemon, id string) string {
		t.Helper()
		out, err := tuiosCLI(t, d.base, "capture-pane", "-s", "mem", "-w", id)
		if err != nil {
			t.Fatalf("capture-pane %s: %v: %s", id, err, out)
		}
		return out
	}

	heapNow := func(d daemon) int64 {
		t.Helper()
		var heap uint64
		for range 3 {
			var err error
			if heap, err = pprofHeapHeld(d.addr); err != nil {
				t.Fatalf("heap of the daemon at %s: %v", d.addr, err)
			}
		}
		return int64(heap)
	}
	leastHeap := func(d daemon) int64 {
		t.Helper()
		least := heapNow(d)
		for range 10 {
			time.Sleep(100 * time.Millisecond)
			least = min(least, heapNow(d))
		}
		return least
	}

	swept, held := start("1"), start("3600")
	before := map[string]int64{}
	for _, d := range []daemon{swept, held} {
		resize(d, width)
		for _, id := range d.ids {
			if out, err := tuiosCLI(t, d.base, "send-text", "-s", "mem", "-w", id, fill); err != nil {
				t.Fatalf("send-text: %v: %s", err, out)
			}
		}
		deadline := time.Now().Add(time.Minute)
		for _, id := range d.ids {
			for !strings.Contains(capture(d, id), "FILL2DONE") {
				if time.Now().After(deadline) {
					t.Fatalf("window %s never printed its line:\n%s", id, capture(d, id))
				}
				time.Sleep(100 * time.Millisecond)
			}
		}
		before[d.addr] = leastHeap(d)
		resize(d, narrow)
		resize(d, width)
		resize(d, narrow)
	}

	most := int64(panes * narrow * height * cellLen / 2)
	for _, d := range []daemon{swept, held} {
		after := leastHeap(d)
		kept := after - before[d.addr]
		t.Logf("daemon heap with %d panes at %dx%d: %d KiB before three resizes, %d KiB after (%d KiB kept)",
			panes, narrow, height, before[d.addr]/1024, after/1024, kept/1024)
		if kept > most {
			t.Errorf("ASSERTION: three resizes left %d KiB more heap in the daemon, want at most %d KiB (half a %dx%d screen of cells per pane)",
				kept/1024, most/1024, narrow, height)
		}
	}

	resize(swept, 150)
	resize(held, 150)
	time.Sleep(300 * time.Millisecond)
	for i := range swept.ids {
		got, want := capture(swept, swept.ids[i]), capture(held, held.ids[i])
		if got != want {
			t.Fatalf("ASSERTION: after the sweep, a resize to 150 columns laid pane %d out differently from the daemon without a sweep:\n--- swept ---\n%s\n--- kept ---\n%s", i, got, want)
		}
		rows := strings.Split(got, "\n")
		end := -1
		for r, row := range rows {
			if strings.Contains(row, "FILL2DONE") {
				end = r
				break
			}
		}
		if end < 2 {
			t.Fatalf("ASSERTION: no rows of the line above its marker after the resize:\n%s", got)
		}
		for _, row := range rows[:end-1] {
			if len(row) != 150 {
				t.Fatalf("ASSERTION: a wrapped row of the line is %d columns after a resize to 150, want 150: %q\n%s", len(row), row, got)
			}
		}
		if joined := strings.Join(rows[:end], ""); !strings.HasSuffix(line.String(), joined) {
			t.Fatalf("ASSERTION: the rows above the marker do not read back as the end of the line after the resize:\n%s", got)
		}
	}
}
