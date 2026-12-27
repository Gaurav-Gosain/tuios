package tuie2e

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

func TestScrollingSwapWindow(t *testing.T) {
	base := t.TempDir()
	writeConfig(t, base, "[startup]\nopen_default_window = true\ntiled = true\nlayout = \"scrolling\"\n[appearance]\nscroll_column_width = 30\n")
	term := startIn(t, base, startOpts{cols: 120, rows: 30, args: []string{"new", "strip"}})
	waitWindowCount(t, term, 1, "first column")
	for n := 2; n <= 3; n++ {
		mustCLI(t, base, "run-command", "NewWindow")
		waitWindowCount(t, term, n, "another column")
	}
	ids := stripOrder(waitForSettledGeometry(t, base, 3))
	names := []string{"ALPHA", "BRAVO", "CHARLIE"}
	for i, id := range ids {
		focusAndName(t, base, id, names[i])
	}
	waitText(t, term, "all three titles", names...)
	before := waitForSettledGeometry(t, base, 3)
	check := func(order ...int) {
		t.Helper()
		rects := waitForSettledGeometry(t, base, 3)
		if err := term.WaitStable(uiTimeout); err != nil {
			t.Fatal(err)
		}
		screen := term.Snapshot()
		last := -1
		for slot, i := range order {
			want := rectByID(t, before, ids[slot]).X
			if got := rectByID(t, rects, ids[i]).X; got != want {
				t.Errorf("%s has x=%d, want %d", names[i], got, want)
			}
			pos := strings.Index(screen, names[i])
			if pos <= last {
				t.Fatalf("expected titles in order %v, got:\n%s", order, screen)
			}
			last = pos
		}
	}
	check(0, 1, 2)
	mustCLI(t, base, "swap-window", "-s", "strip", "-w", names[1], names[2])
	check(0, 2, 1)
	waitStripFocus(t, base, ids[2], "after swapping the focused target")

	if err := term.SendKeys(tuitest.Ctrl('b'), "d"); err != nil {
		t.Fatal(err)
	}
	waitExit(t, term, "after detaching")
	mustCLI(t, base, "swap-window", "-s", "strip", "-w", names[0], names[2])
	detached := waitForSettledGeometryIn(t, base, "strip", 3)
	if got := stripOrder(detached); got[0] != ids[2] || got[1] != ids[0] || got[2] != ids[1] {
		t.Errorf("detached swap left panes at %+v", detached)
	}
	term = attachIn(t, base, "strip", startOpts{cols: 120, rows: 30})
	waitText(t, term, "titles after reattaching", names...)
	check(2, 0, 1)
	waitStripFocus(t, base, ids[2], "after the detached swap")

	if err := term.SendKeys(tuitest.Ctrl('b'), "t", "f"); err != nil {
		t.Fatal(err)
	}
	waitText(t, term, "floating pane", "Window: floating")
	floating := waitForSettledGeometry(t, base, 3)
	for _, pair := range [][2]string{{names[1], names[2]}, {names[2], names[1]}} {
		out, err := tuiosCLI(t, base, "swap-window", "-s", "strip", "-w", pair[0], pair[1])
		if code := exitCode(t, err); code <= 0 || !strings.Contains(out, "both panes must be tiled") {
			t.Fatalf("swap %v returned %d: %s", pair, code, out)
		}
		if after := waitForSettledGeometry(t, base, 3); !sameGeometry(floating, after) {
			t.Fatalf("refused swap %v moved panes from %+v to %+v", pair, floating, after)
		}
	}
	waitStripFocus(t, base, ids[2], "after refusing a floating pane")
}
