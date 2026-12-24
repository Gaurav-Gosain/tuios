package tuie2e

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

// Two collections clear the pool and its victim cache. The heap profile
// can lag by two more collections. Count the buffers for the decoded history,
// the visible grid and the reflow plan separately from the rest of the heap.
func checkReflowScratch(t *testing.T, addr, name string, most int64) {
	t.Helper()
	sites := []string{"/vt.(*Scrollback).decodeRows+", "/vt.(*grid).appendReflowRows+", "/vt.newPlan+"}
	var held uint64
	for range 4 {
		var err error
		held, err = pprofHeldIn(addr, sites)
		if err != nil {
			t.Fatalf("read the heap of the %s: %v", name, err)
		}
	}
	t.Logf("The %s kept %d KiB of reflow scratch after three resizes.", name, held/1024)
	if int64(held) > most {
		t.Errorf("ASSERTION: the %s kept %d KiB of reflow scratch after three resizes. The limit is %d KiB.", name, held/1024, most/1024)
	}
}

// TestClientReleasesEmulatorScratch checks two clients with different cleanup
// intervals. Both must return reflow buffers after each resize. Only the client
// that runs maintenance must release the alternate grid after a program exits.
// Both must draw the same screen and preserve a running program's grid.
//
// See NEGATIVE_CONTROLS.md under "Client emulator buffers released by the
// maintenance tick".
func TestClientReleasesEmulatorScratch(t *testing.T) {
	const (
		panes      = 4
		cols       = 240
		narrow     = 220
		rows       = 72
		cellLen    = 112
		altCellLen = 8
	)
	const fill = `awk 'BEGIN{for(i=1;i<=20000;i++) printf "%d,", i; print ""}'; echo FILL$((1+1))DONE` + "\n"
	const fullScreen = `printf '\033[?1049h'; seq 1 3000; printf '\033[?1049l'; echo ALT$((1+1))DONE` + "\n"
	const corner = `printf '\033[?1049h\033[999;999H\033[6D%sR' CORNE; sleep 2; printf '\033[H%sN' AGAI; read x; printf '\033[?1049l'; echo BACK$((1+1))HOME` + "\n"

	type client struct {
		name, base, addr string
		term             *tuitest.Terminal
		ids              []string
	}
	t.Setenv("TUIOS_CLEANUP_SECONDS", "3600")
	start := func(name, releaseSeconds string) *client {
		t.Helper()
		base := t.TempDir()
		killDaemon(t, base)
		startDaemonWithPprof(t, base)
		if out, err := tuiosCLI(t, base, "--version"); err == nil && strings.Contains(out, "[ghostty backend]") {
			t.Skip("libghostty-vt keeps no reflow scratch or alternate screen of tuios's to release")
		}
		addr := fmt.Sprintf("127.0.0.1:%d", freePort(t))
		term := startIn(t, base, startOpts{
			cols: cols, rows: rows,
			args: []string{"new", "mem", "--pprof", addr},
			env:  []string{"TUIOS_CLEANUP_SECONDS=" + releaseSeconds, "GODEBUG=memprofilerate=4096"},
		})
		waitBoot(t, term)
		for i := 1; i <= panes; i++ {
			newWindow(t, term)
			if i == 1 {
				enableTiling(t, term)
			}
		}
		return &client{name: name, base: base, addr: addr, term: term, ids: windowIDs(t, base, "mem")}
	}
	run := func(c *client, text, marker string) {
		t.Helper()
		for _, id := range c.ids {
			if out, err := tuiosCLI(t, c.base, "send-text", "-s", "mem", "-w", id, text); err != nil {
				t.Fatalf("send-text: %v: %s", err, out)
			}
		}
		if err := c.term.WaitFor(func(s tuitest.Screen) bool {
			return strings.Count(s.Text(), marker) >= panes
		}, time.Minute); err != nil {
			t.Fatalf("the %s client never showed %s in every pane: %v\n%s", c.name, marker, err, c.term.Snapshot())
		}
	}
	resize := func(c *client, w int) {
		t.Helper()
		if err := c.term.Resize(w, rows); err != nil {
			t.Fatalf("resize the %s client to %dx%d: %v", c.name, w, rows, err)
		}
		waitWSSizeIn(t, c.base, "mem", w, rows, "after a resize")
		waitSpanRight(t, c.term, w, "after a resize")
		if err := c.term.WaitStable(10 * time.Second); err != nil {
			t.Fatalf("the %s client never settled after a resize to %dx%d: %v", c.name, w, rows, err)
		}
	}
	grid := func(c *client) int64 {
		t.Helper()
		n, err := pprofHeldIn(c.addr, gridSlabSites)
		if err != nil {
			t.Fatalf("grid cells of the %s client: %v", c.name, err)
		}
		return int64(n)
	}
	most := int64(panes * (cols / 2) * (rows / 2) * cellLen / 2)
	same := func(what string, a, b *client) {
		t.Helper()
		for _, c := range []*client{a, b} {
			if err := c.term.WaitFor(func(s tuitest.Screen) bool {
				return !strings.Contains(s.Text(), "▎")
			}, 15*time.Second); err != nil {
				t.Fatalf("a notice never cleared from the %s client: %v\n%s", c.name, err, c.term.Snapshot())
			}
			if err := c.term.WaitStable(10 * time.Second); err != nil {
				t.Fatalf("the %s client never settled %s: %v", c.name, what, err)
			}
		}
		got, kept := a.term.SnapshotStyled(), b.term.SnapshotStyled()
		if got == kept {
			return
		}
		gotRows, keptRows := strings.Split(got, "\n"), strings.Split(kept, "\n")
		for i := range min(len(gotRows), len(keptRows)) {
			if gotRows[i] != keptRows[i] {
				t.Fatalf("ASSERTION: %s, the client that released drew row %d differently from a client that kept its buffers:\n--- released ---\n%q\n--- kept ---\n%q\n--- released screen ---\n%s\n--- kept screen ---\n%s",
					what, i, gotRows[i], keptRows[i], a.term.Snapshot(), b.term.Snapshot())
			}
		}
		t.Fatalf("ASSERTION: %s, the client that released drew %d rows where a client that kept its buffers drew %d", what, len(gotRows), len(keptRows))
	}

	released, kept := start("releasing", "1"), start("keeping", "3600")
	both := []*client{released, kept}

	for _, c := range both {
		run(c, fill, "FILL2DONE")
		resize(c, narrow)
		resize(c, cols)
		resize(c, narrow)
	}
	time.Sleep(3 * time.Second)
	for _, c := range both {
		checkReflowScratch(t, c.addr, c.name+" client", most)
	}
	gridBefore := grid(kept) - grid(released)

	for _, c := range both {
		run(c, fullScreen, "ALT2DONE")
	}
	time.Sleep(3 * time.Second)
	alt := grid(kept) - grid(released) - gridBefore
	t.Logf("vt grid cells after %d panes left a full-screen program: %d KiB more on the client that kept its buffers (%d KiB/pane)",
		panes, alt/1024, alt/1024/panes)
	if altWant := int64(panes * (cols / 2) * (rows / 2) * altCellLen / 2); alt < altWant {
		t.Fatalf("ASSERTION: the client released %d KiB of alternate screen across %d panes, want at least %d KiB (half a %dx%d pane of compact cells per pane)",
			alt/1024, panes, altWant/1024, cols/2, rows/2)
	}

	for _, c := range both {
		resize(c, cols)
	}
	same("after a resize", released, kept)

	for _, c := range both {
		run(c, corner, "AGAIN")
	}
	same("with a full-screen program on the alternate screen", released, kept)
	for _, c := range both {
		run(c, "\n", "BACK2HOME")
	}
	same("once the program went back to the shell", released, kept)
}
