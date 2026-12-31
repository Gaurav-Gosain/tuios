package terminal

import (
	"errors"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"tuios.dev/vt/snapshot"
)

// TestAHistoryPageWaitsForReaders holds the read lock the renderer holds
// while it draws, and checks that a history page read meanwhile lands only
// after the lock is let go. A page that lands mid-frame makes the frame show
// a line the rest of the frame was drawn without.
//
// Negative control: with readHistoryPage storing the page under the read
// lock alone, the history changes while the reader holds the lock.
func TestAHistoryPageWaitsForReaders(t *testing.T) {
	w := NewDaemonWindow("history-lock", "pane", 0, 0, 80, 24, 0, "pty-history-lock", nil, config.DefaultScrollbackLines)
	if w == nil {
		t.Fatal("NewDaemonWindow returned nil")
	}
	t.Cleanup(w.Close)
	r := w.remoteState()
	gen := func() uint64 {
		r.mu.Lock()
		defer r.mu.Unlock()
		return r.gen
	}
	fetched := make(chan struct{})
	fetch := func(int64, int) (*snapshot.HistoryPage, error) {
		close(fetched)
		return nil, errors.New("no page")
	}
	before := gen()
	w.RLockIO()
	done := make(chan struct{})
	go func() {
		w.readHistoryPage(r, fetch, pageRequest{})
		close(done)
	}()
	<-fetched
	select {
	case <-done:
		w.RUnlockIO()
		t.Fatal("the history page landed while a reader held the lock")
	case <-time.After(200 * time.Millisecond):
	}
	if gen() != before {
		w.RUnlockIO()
		t.Fatal("the history changed while a reader held the lock")
	}
	w.RUnlockIO()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the history page never landed after the reader let go")
	}
	if gen() == before {
		t.Fatal("the history page did not change the history")
	}
}
