package terminal

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"tuios.dev/vt"
	"tuios.dev/vt/snapshot"
)

const historyTestWidth, historyTestHeight = 20, 4

type historyTestSource struct {
	mu   sync.Mutex
	term vt.Terminal
}

func newHistoryTestSource(t *testing.T, limit int) *historyTestSource {
	t.Helper()
	source := &historyTestSource{term: vt.NewWithScrollback(historyTestWidth, historyTestHeight, limit)}
	t.Cleanup(func() {
		source.mu.Lock()
		defer source.mu.Unlock()
		_ = source.term.Close()
	})
	if _, ok := source.term.ScrollbackBase(); !ok {
		t.Skip("this backend does not number its history")
	}
	return source
}

func (s *historyTestSource) feed(prefix string, from, to int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := from; i < to; i++ {
		_, _ = s.term.Write(fmt.Appendf(nil, "%s %03d\r\n", prefix, i))
	}
}

func (s *historyTestSource) clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.term.ClearScrollback()
	_, _ = s.term.Write([]byte("\x1b[2J\x1b[H"))
}

func (s *historyTestSource) page(before int64, max int) (*snapshot.HistoryPage, error) {
	s.mu.Lock()
	page, finish := snapshot.CaptureHistoryPage(s.term, before, max)
	s.mu.Unlock()
	finish()
	return page, nil
}

func newHistoryTestWindow(t *testing.T, fetch HistoryFetch) *Window {
	t.Helper()
	w := NewDaemonWindow("history-test", "history", 0, 0, historyTestWidth+2, historyTestHeight+2, 0, "test", make(chan struct{}, 1), 1000)
	w.SetHistorySource(fetch)
	t.Cleanup(w.Close)
	return w
}

func (s *historyTestSource) applyFrame(t *testing.T, w *Window) {
	t.Helper()
	s.mu.Lock()
	state, finish := snapshot.CapturePacked(s.term, historyTestWidth, historyTestHeight, -1, 0)
	s.mu.Unlock()
	finish()

	w.LockIO()
	defer w.UnlockIO()
	w.ClearScrollback()
	if err := snapshot.Apply(w.Terminal, state); err != nil {
		t.Fatal(err)
	}
	w.NoteDaemonHistory(state.ScrollbackBase, state.ScrollbackEpoch, state.ScrollbackNumbered)
}

func historyTestLine(w *Window, index int) string {
	w.RLockIO()
	defer w.RUnlockIO()
	line := w.ScrollbackLine(index)
	return strings.TrimSpace(line.String())
}

func awaitHistoryTestLine(t *testing.T, w *Window, index int, want string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for got := historyTestLine(w, index); got != want; got = historyTestLine(w, index) {
		if got != "" {
			t.Fatalf("history row %d is %q, want %q", index, got, want)
		}
		if time.Now().After(deadline) {
			t.Fatalf("history row %d never loaded, want %q", index, want)
		}
		time.Sleep(time.Millisecond)
	}
}

func awaitHistorySignal(t *testing.T, ready <-chan struct{}, description string) {
	t.Helper()
	select {
	case <-ready:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for %s", description)
	}
}

func TestRemoteHistoryRefreshesCachedPartialPage(t *testing.T) {
	source := newHistoryTestSource(t, 1000)
	w := newHistoryTestWindow(t, source.page)
	source.feed("line", 0, 100)
	source.applyFrame(t, w)
	awaitHistoryTestLine(t, w, 0, "line 000")

	source.feed("line", 100, 130)
	source.applyFrame(t, w)
	if n := w.ScrollbackLenSync(); n <= 100 {
		t.Fatalf("frame exposed %d rows, so row 100 is outside the history", n)
	}
	awaitHistoryTestLine(t, w, 100, "line 100")
	awaitHistoryTestLine(t, w, 0, "line 000")
}

func TestRemoteHistoryDiscardsInvalidatedReplies(t *testing.T) {
	for _, change := range []string{"clear", "renumber", "reconnect"} {
		t.Run(change, func(t *testing.T) {
			old := newHistoryTestSource(t, 1000)
			old.feed("old", 0, 100)
			arrived := make(chan struct{})
			block := make(chan struct{})
			release := sync.OnceFunc(func() { close(block) })
			fetchingNew := make(chan struct{})
			signalNew := sync.OnceFunc(func() { close(fetchingNew) })
			blockNew := make(chan struct{})
			releaseNew := sync.OnceFunc(func() { close(blockNew) })
			fetchCurrent := func(source *historyTestSource) HistoryFetch {
				return func(before int64, max int) (*snapshot.HistoryPage, error) {
					signalNew()
					<-blockNew
					return source.page(before, max)
				}
			}
			fetchAgain := fetchCurrent(old)
			var first atomic.Bool
			w := newHistoryTestWindow(t, func(before int64, max int) (*snapshot.HistoryPage, error) {
				if first.Swap(true) {
					return fetchAgain(before, max)
				}
				page, err := old.page(before, max)
				close(arrived)
				<-block
				return page, err
			})
			t.Cleanup(release)
			t.Cleanup(releaseNew)
			old.applyFrame(t, w)
			if line := historyTestLine(w, 0); line != "" {
				t.Fatalf("history was cached before the first fetch: %q", line)
			}
			awaitHistorySignal(t, arrived, "old history reply to be held")

			source, expected := old, "new 000"
			switch change {
			case "clear":
				source.clear()
				source.feed("new", 0, 60)
			case "renumber":
				source.mu.Lock()
				source.term.SetScrollbackBase(12)
				source.mu.Unlock()
				expected = "old 000"
			case "reconnect":
				source = newHistoryTestSource(t, 1000)
				source.feed("new", 0, 100)
				w.ForgetDaemonHistory()
				w.SetHistorySource(fetchCurrent(source))
			}

			source.applyFrame(t, w)
			length := w.ScrollbackLenSync()
			if line := historyTestLine(w, 0); line != "" {
				t.Fatalf("old history was visible after invalidation: %q", line)
			}
			release()
			awaitHistorySignal(t, fetchingNew, "new history request to follow the old reply")

			if line := historyTestLine(w, 0); line != "" {
				t.Errorf("invalidated reply repopulated the cache with %q", line)
			}
			if n := w.ScrollbackLenSync(); n != length {
				t.Errorf("invalidated reply changed history length from %d to %d", length, n)
			}
			releaseNew()
			awaitHistoryTestLine(t, w, 0, expected)
		})
	}
}

func TestRemoteHistoryOldReplyKeepsNewerEvictionBoundary(t *testing.T) {
	source := newHistoryTestSource(t, 100)
	source.feed("line", 0, 80)
	arrived := make(chan struct{})
	block := make(chan struct{})
	release := sync.OnceFunc(func() { close(block) })
	w := newHistoryTestWindow(t, func(before int64, max int) (*snapshot.HistoryPage, error) {
		page, err := source.page(before, max)
		close(arrived)
		<-block
		return page, err
	})
	t.Cleanup(release)
	source.applyFrame(t, w)
	_ = historyTestLine(w, 0)
	awaitHistorySignal(t, arrived, "history reply captured before eviction")

	source.feed("line", 80, 150)
	source.applyFrame(t, w)
	if n := w.ScrollbackLenSync(); n != 100 {
		t.Fatalf("new frame exposed %d rows, want 100", n)
	}
	release()
	awaitHistorySignal(t, w.PTYDataChan, "page read to wake the window")

	if n := w.ScrollbackLenSync(); n != 100 {
		t.Errorf("old reply expanded the daemon's 100-row window to %d rows", n)
	}
	if line := historyTestLine(w, 0); line != "line 047" {
		t.Errorf("old reply moved the first history row to %q, want line 047", line)
	}
}

func TestRemoteHistoryRetriesAnUnextendedPage(t *testing.T) {
	source := newHistoryTestSource(t, 1000)
	source.feed("line", 0, 100)
	first, err := source.page(historyPageLines, historyPageLines)
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	retryStarted := make(chan struct{})
	signalRetry := sync.OnceFunc(func() { close(retryStarted) })
	w := newHistoryTestWindow(t, func(before int64, max int) (*snapshot.HistoryPage, error) {
		if calls.Add(1) <= 2 {
			return first, nil
		}
		signalRetry()
		return source.page(before, max)
	})
	source.applyFrame(t, w)
	awaitHistoryTestLine(t, w, 0, "line 000")
	awaitHistorySignal(t, w.PTYDataChan, "first page to be displayed")

	source.feed("line", 100, 130)
	source.applyFrame(t, w)
	_ = historyTestLine(w, 100)
	awaitHistorySignal(t, w.PTYDataChan, "unchanged refresh to complete")
	if line := historyTestLine(w, 100); line != "" {
		t.Fatalf("an unchanged page returned the missing row as %q", line)
	}
	select {
	case <-retryStarted:
		t.Fatal("copy mode retried immediately after a reply without new rows")
	case <-time.After(historyRetry):
	}
	awaitHistoryTestLine(t, w, 100, "line 100")
	if n := calls.Load(); n != 3 {
		t.Fatalf("got %d fetches, want initial, unchanged, and successful retry", n)
	}
}
