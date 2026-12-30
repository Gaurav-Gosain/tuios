package tuie2e

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

func TestDaemonUpgradeKeepsHistory(t *testing.T) {
	requireReal(t, "live upgrade execs a new binary")
	base := t.TempDir()
	writeConfig(t, base, "[appearance]\nscrollback_lines = 10000\n")
	startHandoffDaemon(t, base)
	const sess = "history"
	capture := func(id string) []string {
		t.Helper()
		rows, err := daemonScrollback(base, sess, id, 0)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	before := map[string][]string{}
	for i := range 2 {
		name := fmt.Sprintf("pane%d", i)
		id := newCommandWindow(t, base, sess, name, false, "sh", "-c", `awk 'BEGIN {for(i=1;i<=10100;i++) printf "\033[3%dmrow-%05d\033[0m\n",i%8,i}'; echo ready; exec sleep 600`)
		waitHandoffPane(t, base, sess, id, regexp.MustCompile("ready"), 30*time.Second)
		before[id] = capture(id)
		if len(before[id]) < 10000 {
			t.Fatalf("only %d rows before upgrade", len(before[id]))
		}
	}
	for range 2 {
		img := helloImage(t, base)
		mustCall(t, base, "test-handoff", map[string]any{"binary": copyTuios(t)})
		awaitNewImage(t, base, img, 30*time.Second)
		for id, want := range before {
			if got := capture(id); !slices.Equal(got, want) {
				t.Errorf("pane %s has %d rows starting at %q, want %d starting at %q", id, len(got), got[0], len(want), want[0])
			}
		}
	}

	for id, want := range before {
		mustCall(t, base, "resize", map[string]any{"session": sess, "window": id, "width": 63, "height": 40})
		if got := capture(id); !slices.Contains(got, want[0]) || !slices.Contains(got, "row-10100") {
			t.Fatalf("pane %s lost rows after resize", id)
		}
		mustCall(t, base, "clear-history", map[string]any{"session": sess, "window": id})
		if got := capture(id); len(got) > 41 || slices.Contains(got, want[0]) {
			t.Fatalf("pane %s kept %d rows after clear", id, len(got))
		}
	}
}

func TestDaemonUpgradeHistoryRecovery(t *testing.T) {
	requireReal(t, "live upgrade execs a new binary")
	for _, tc := range []struct{ name, setting string }{
		{"fallback", "handoff_fail=error"}, {"keeper", "handoff_crash=adopt"}, {"low memory", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := t.TempDir()
			var env []string
			if tc.setting != "" {
				env = []string{knob(tc.setting)}
			} else {
				file := filepath.Join(base, "memory")
				if err := os.WriteFile(file, []byte("MemTotal: 8388608 kB\nMemAvailable: 1024 kB\n"), 0600); err != nil {
					t.Fatal(err)
				}
				env = []string{"TUIOS_MEMINFO=" + file}
			}
			startHandoffDaemon(t, base, env...)
			const sess = "recover"
			id := newCommandWindow(t, base, sess, "rows", false, "sh", "-c", "seq 1 4200; echo ready; exec sleep 600")
			waitHandoffPane(t, base, sess, id, regexp.MustCompile("ready"), 30*time.Second)
			before, err := daemonScrollback(base, sess, id, 0)
			if err != nil || len(before) < 4200 {
				t.Fatalf("got %d rows: %v", len(before), err)
			}
			img := helloImage(t, base)
			mustCall(t, base, "test-handoff", map[string]any{"binary": copyTuios(t)})
			awaitNewImage(t, base, img, 30*time.Second)
			stats := handoffStats(t, base)
			after, err := daemonScrollback(base, sess, id, 0)
			if err != nil {
				t.Fatal(err)
			}
			if tc.setting == "" {
				if len(after) < 1000 || len(after) > 1100 || stats["history_omitted"] != float64(len(before)-len(after)) || !slices.Equal(after, before[len(before)-len(after):]) {
					t.Fatalf("kept %d of %d rows, stats %v", len(after), len(before), stats)
				}
				want := fmt.Sprintf("left out %d older history rows", len(before)-len(after))
				waitUntil(t, "log the omitted count", 5*time.Second, func() (bool, string) {
					log, _ := os.ReadFile(filepath.Join(xdgDir(base, "XDG_STATE_HOME"), "tuios", "daemon.log"))
					return strings.Contains(string(log), want), want
				})
			} else if !slices.Equal(before, after) || stats["fallback"] != true {
				t.Fatalf("kept %d of %d rows, stats %v", len(after), len(before), stats)
			}
		})
	}
}

func TestDaemonUpgradeHistoryInCopyMode(t *testing.T) {
	requireReal(t, "live upgrade execs a new binary")
	base := t.TempDir()
	writeConfig(t, base, copyCursorConfig+"[appearance]\nscrollback_lines = 10000\n")
	startHandoffDaemon(t, base)
	const sess = "copy-history"
	id := newCommandWindow(t, base, sess, "rows", false, "sh", "-c", `printf 'HIST%d\n' $(seq 1 9000); echo ready; exec sleep 600`)
	waitHandoffPane(t, base, sess, id, regexp.MustCompile("ready"), 30*time.Second)
	opts := copyColorOpts
	opts.args = []string{"attach", sess}
	term := startIn(t, base, opts)
	if err := term.WaitForText("ready", bootTimeout); err != nil {
		t.Fatal(err)
	}
	enterCopyModeHere(t, term, "read old rows")
	sendKeys(t, term, "g", "g")
	check := func() {
		t.Helper()
		if err := term.WaitFor(func(s tuitest.Screen) bool {
			_, _, ok := copyCursorCell(s)
			return ok && hasHistRun(s.Text(), 1, 5)
		}, uiTimeout); err != nil {
			t.Fatalf("expected the first five history rows and the copy cursor\n%s", term.Snapshot())
		}
	}
	check()
	img := helloImage(t, base)
	mustCall(t, base, "test-handoff", map[string]any{"binary": copyTuios(t)})
	awaitNewImage(t, base, img, 30*time.Second)
	waitUntil(t, "client reattaches", bootTimeout, func() (bool, string) { return sessionAttached(t, base, sess), "waiting for the client" })
	check()
	sendKeys(t, term, "G")
	if err := term.WaitFor(func(s tuitest.Screen) bool { return strings.Contains(s.Text(), "HIST9000") }, uiTimeout); err != nil {
		t.Fatalf("copy mode did not move to the last row\n%s", term.Snapshot())
	}
}

func TestDaemonUpgradeHistoryDuringOutput(t *testing.T) {
	requireReal(t, "live upgrade execs a new binary")
	base := t.TempDir()
	writeConfig(t, base, "[appearance]\nscrollback_lines = 10000\n")
	startHandoffDaemon(t, base)
	const sess = "output"
	gate := filepath.Join(base, "continue")
	id := newCommandWindow(t, base, sess, "producer", false, "sh", "-c", `seq 1 6000; while [ ! -e "$1" ]; do sleep 0.01; done; seq 6001 9800; echo done; exec sleep 600`, "sh", gate)
	waitHandoffPane(t, base, sess, id, regexp.MustCompile("^6000$"), 30*time.Second)
	img := helloImage(t, base)
	mustCall(t, base, "test-handoff", map[string]any{"hold_ms": 500})
	if err := os.WriteFile(gate, nil, 0600); err != nil {
		t.Fatal(err)
	}
	awaitNewImage(t, base, img, 30*time.Second)
	waitHandoffPane(t, base, sess, id, regexp.MustCompile("^done$"), 30*time.Second)
	rows, err := daemonScrollback(base, sess, id, 0)
	if err != nil || len(rows) < 9800 {
		t.Fatalf("captured %d rows: %v", len(rows), err)
	}
	for i := range 9800 {
		if rows[i] != strconv.Itoa(i+1) {
			t.Fatalf("got %q at row %d", rows[i], i+1)
		}
	}
}

func TestDaemonUpgradeHistoryWheelPosition(t *testing.T) {
	requireReal(t, "live upgrade execs a new binary")
	base := t.TempDir()
	startHandoffDaemon(t, base)
	const sess = "wheel-history"
	id := newCommandWindow(t, base, sess, "rows", false, "sh", "-c", `printf 'LINE-%d-END\n' $(seq 1 6000); exec sleep 600`)
	waitHandoffPane(t, base, sess, id, regexp.MustCompile("LINE-6000-END"), 30*time.Second)
	term := attachIn(t, base, sess, startOpts{cols: 120, rows: 40})
	waitWindowCount(t, term, 1, "the only pane")
	enterTerminalMode(t, term)
	col, row := paneCell(t, term)
	wheelAt(t, term, col, row, tuitest.MouseWheelUp, 25)
	waitScrolledTo(t, term, "LINE", "wheel scroll", func(n int) bool { return n > 0 && n < 5980 })
	before := settledScroll(t, term, "LINE")
	img := helloImage(t, base)
	mustCall(t, base, "test-handoff", map[string]any{"binary": copyTuios(t)})
	awaitNewImage(t, base, img, 30*time.Second)
	waitUntil(t, "client reattaches", bootTimeout, func() (bool, string) { return sessionAttached(t, base, sess), "waiting for the client" })
	waitScrolledTo(t, term, "LINE", "restored scroll position", func(n int) bool { return n == before })
	if after := settledScroll(t, term, "LINE"); after != before {
		t.Fatalf("wheel view moved from %d to %d", before, after)
	}
}

func TestDaemonUpgradeKeepsHiddenSelection(t *testing.T) {
	requireReal(t, "live upgrade execs a new binary")
	base := t.TempDir()
	writeConfig(t, base, "[appearance]\nscrollback_lines = 10000\n"+copyCursorConfig)
	startHandoffDaemon(t, base)
	const sess = "hidden-copy"
	id := newCommandWindow(t, base, sess, "rows", false, "sh", "-c", `printf 'HIST%d\n' $(seq 1 9000); echo ready; exec sleep 600`)
	waitHandoffPane(t, base, sess, id, regexp.MustCompile("ready"), 30*time.Second)
	opts := copyColorOpts
	opts.args = []string{"attach", sess}
	peer := startIn(t, base, opts)
	out := &lockedBuffer{}
	opts.out = out
	term := startIn(t, base, opts)
	for _, client := range []*tuitest.Terminal{peer, term} {
		if err := client.WaitForText("ready", bootTimeout); err != nil {
			t.Fatal(err)
		}
	}
	enterCopyModeHere(t, term, "select rows outside the local snapshot")
	sendKeys(t, term, "g", "g")
	if err := term.WaitFor(func(s tuitest.Screen) bool { return hasHistRun(s.Text(), 1, 5) }, uiTimeout); err != nil {
		t.Fatal(term.Snapshot())
	}
	sendEach(t, term, "V", "j", "j")
	switchWorkspace(t, peer, "2", 0)
	waitWindowCount(t, term, 0, "hidden pane")
	img := helloImage(t, base)
	mustCall(t, base, "test-handoff", map[string]any{"binary": copyTuios(t)})
	awaitNewImage(t, base, img, 30*time.Second)
	waitUntil(t, "both clients reattach", bootTimeout, func() (bool, string) {
		counts := clientCounts(base)
		return counts[sess] == 2, fmt.Sprint(counts)
	})
	switchWorkspace(t, peer, "1", 1)
	waitWindowCount(t, term, 1, "visible pane")
	if err := term.WaitFor(func(s tuitest.Screen) bool { return hasHistRun(s.Text(), 1, 5) }, uiTimeout); err != nil {
		t.Fatal(term.Snapshot())
	}
	from := len(clipboardWrites(out))
	sendKeys(t, term, tuitest.Enter)
	waitClipboardSequence(t, term, out, from, "HIST1\nHIST2\nHIST3")
}
