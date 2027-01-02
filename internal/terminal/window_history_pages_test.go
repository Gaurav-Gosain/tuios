package terminal

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
	"tuios.dev/vt"
	"tuios.dev/vt/snapshot"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func windowWithDaemonHistory(t testing.TB, rows int) (*Window, vt.Terminal) {
	t.Helper()
	src := vt.NewWithScrollback(80, 24, rows)
	if _, ok := src.ScrollbackBase(); !ok {
		t.Skip("this backend does not number its history")
	}
	for i := range rows + 24 {
		_, _ = fmt.Fprintf(src, "\x1b[3%dmrow %d\x1b[0m the quick brown %s\r\n", i%8, i, strings.Repeat("fox ", i%30))
	}
	w := NewDaemonWindow("history-pages", "pane", 0, 0, 82, 26, 0, "pty-history-pages", nil, config.DefaultScrollbackLines)
	if w == nil {
		t.Fatal("NewDaemonWindow returned nil")
	}
	t.Cleanup(w.Close)
	state := snapshot.Capture(src, 80, 24, 1, 0)
	w.LockIO()
	if err := snapshot.Apply(w.Terminal, state); err != nil {
		w.UnlockIO()
		t.Fatal(err)
	}
	base, _ := src.ScrollbackBase()
	w.NoteDaemonHistory(base, src.ScrollbackEpoch(), true)
	w.UnlockIO()
	w.SetHistorySource(func(before int64, limit int) (*snapshot.HistoryPage, error) {
		page, finish := snapshot.CaptureHistoryPage(src, before, limit)
		finish()
		return page, nil
	})
	return w, src
}

func readAllPages(t testing.TB, w *Window, rows int) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for i := 0; i < rows; i += historyPageLines / 2 {
		for {
			w.RLockIO()
			line := w.ScrollbackLine(i)
			w.RUnlockIO()
			if line != nil {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("line %d never came", i)
			}
			select {
			case <-w.PTYDataChan:
			case <-time.After(5 * time.Millisecond):
			}
		}
	}
}

func decodedLines(w *Window) int {
	r := w.remote.Load()
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, p := range r.pages {
		for _, line := range p.lines {
			if line != nil {
				n++
			}
		}
	}
	return n
}

// TestDaemonHistoryPagesStayPacked scrolls through a history that only the
// daemon holds. Every reader must see the daemon's rows, and only the pages
// read last may stay decoded.
func TestDaemonHistoryPagesStayPacked(t *testing.T) {
	const rows = 6000
	w, src := windowWithDaemonHistory(t, rows)
	readAllPages(t, w, rows-1)
	w.RLockIO()
	defer w.RUnlockIO()
	if n := w.UnreadHistory(); n != 0 {
		t.Fatalf("%d lines are unread", n)
	}
	n := 0
	w.ScrollbackRows(0, rows, func(i int, line uv.Line) bool {
		if want := src.ScrollbackLine(i); !reflect.DeepEqual(line, want) {
			t.Fatalf("row %d is\n%v\nwant\n%v", i, line, want)
		}
		n++
		return true
	})
	if n != rows {
		t.Fatalf("%d rows, want %d", n, rows)
	}
	var before uv.Line
	for i := range rows {
		got := w.ScrollbackLine(i)
		if want := src.ScrollbackLine(i); !reflect.DeepEqual(got, want) {
			t.Fatalf("line %d is\n%v\nwant\n%v", i, got, want)
		}
		if i > 0 && !reflect.DeepEqual(before, src.ScrollbackLine(i-1)) {
			t.Fatalf("reading line %d changed the line before it", i)
		}
		before = got
		wrapped, known := w.ScrollbackSoftWrapped(i)
		wantWrapped, wantKnown := src.ScrollbackSoftWrapped(i)
		if wrapped != wantWrapped || known != wantKnown || w.ScrollbackPadded(i) != src.ScrollbackPadded(i) {
			t.Fatalf("line %d has other flags", i)
		}
	}
	if n := decodedLines(w); n == 0 || n > maxDecodedPages*historyPageLines {
		t.Errorf("%d lines stay decoded, want at most %d", n, maxDecodedPages*historyPageLines)
	}
	found, want := 0, 0
	w.SearchScrollback(0, rows, "row 59", false, func(int, int, int) bool { found++; return true })
	src.SearchScrollback(0, rows, "row 59", false, func(int, int, int) bool { want++; return true })
	if found != want || want == 0 {
		t.Errorf("the search finds %d, want %d", found, want)
	}
	var got, all strings.Builder
	w.AppendScrollbackSelection(&got, 10, 2, 5000, 9)
	src.AppendScrollbackSelection(&all, 10, 2, 5000, 9)
	if got.String() != all.String() {
		t.Error("the selection differs from the daemon's")
	}
}

func BenchmarkSearchDaemonHistory(b *testing.B) {
	const rows = 9000
	w, _ := windowWithDaemonHistory(b, rows)
	readAllPages(b, w, rows-1)
	b.ReportAllocs()
	for b.Loop() {
		w.RLockIO()
		w.SearchScrollback(0, rows, "row 59", false, func(int, int, int) bool { return true })
		w.RUnlockIO()
	}
}

func BenchmarkSearchDaemonHistoryQueries(b *testing.B) {
	const rows = 9000
	w, _ := windowWithDaemonHistory(b, rows)
	readAllPages(b, w, rows-1)
	for _, tc := range []struct {
		name  string
		query string
	}{
		{"rare", "row 5900"},
		{"dense", "row"},
		{"short", "59"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				w.RLockIO()
				w.SearchScrollback(0, rows, tc.query, false, func(int, int, int) bool { return true })
				w.RUnlockIO()
			}
		})
	}
}

// TestPaneTextRowsAskForDaemonHistory: a walk over the rows of a pane's text
// asks the daemon for the rows that only it holds, as reading them one by one
// does, and gives the daemon's rows when they came.
func TestPaneTextRowsAskForDaemonHistory(t *testing.T) {
	const rows = 1500
	w, src := windowWithDaemonHistory(t, rows)
	walk := func(from, end int) (read int) {
		w.RLockIO()
		defer w.RUnlockIO()
		next := max(from, 0)
		w.paneTextOf().ScrollbackRows(from, end, func(i int, line uv.Line) bool {
			if i != next {
				t.Fatalf("row %d came after row %d", i, next-1)
			}
			next++
			if line != nil {
				read++
				if want := src.ScrollbackLine(i); !reflect.DeepEqual(line, want) {
					t.Fatalf("row %d is\n%v\nwant\n%v", i, line, want)
				}
			}
			return true
		})
		if next != min(end, w.ScrollbackLen()) {
			t.Fatalf("the walk ended before row %d", next)
		}
		return read
	}
	deadline := time.Now().Add(20 * time.Second)
	for walk(-3, rows+5) < rows {
		if time.Now().After(deadline) {
			t.Fatal("the rows of the daemon never came")
		}
		select {
		case <-w.PTYDataChan:
		case <-time.After(5 * time.Millisecond):
		}
	}
	if n := walk(rows-40, rows-2); n != 38 {
		t.Fatalf("%d rows, want 38", n)
	}
}

func TestSearchKeepsNewestCachedPage(t *testing.T) {
	w, _ := windowWithDaemonHistory(t, (maxHistoryPages+2)*historyPageLines)
	span := w.remoteLines()
	last := pageIndex(span.first + int64(span.n) - 1)
	i := int(last*historyPageLines - span.first)
	r := w.remote.Load()
	for _, idx := range []int64{last, pageIndex(span.first), pageIndex(span.first) + 1} {
		req := pageRequest{wantedPage: wantedPage{idx: idx, local: span.local}, gen: r.gen, drops: r.drops}
		if !w.readHistoryPage(r, r.fetch, req) {
			t.Fatalf("Could not load page %d", idx)
		}
	}
	w.LoadSearchHistory()
	var found bool
	w.ScrollbackRows(i, i+1, func(_ int, line uv.Line) bool {
		found = line != nil
		return true
	})
	if !found {
		t.Fatalf("The search evicted row %d from the newest page", i)
	}
}
