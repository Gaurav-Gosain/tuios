package session

import (
	"os"
	"runtime/pprof"
	"sync"
	"testing"
	"time"
)

// TestListingSessionsDoesNotHoldTheManagerWhileAPaneStarts lists the sessions
// while one of them starts a pane and another session is being created.
//
// A pane start holds its session's pane lock and asks the manager for the
// session, to size the pane's cells. ListSessions held the manager's lock
// while it read every session, which waits for that pane lock. A session
// create or kill that arrived in between waits to write the manager, and a
// waiting writer turns every new reader away, the pane start among them. The
// three then waited on each other for good, and with them every caller that
// looks a session up, which is every verb.
//
// NEGATIVE CONTROL: with ListSessions reading Session.Info under the manager's
// lock, the three calls never return.
func TestListingSessionsDoesNotHoldTheManagerWhileAPaneStarts(t *testing.T) {
	t.Cleanup(useResurrectionDir(t.TempDir()))
	m := NewManager()

	var once sync.Once
	inPaneStart := make(chan struct{})
	letGo := make(chan struct{})
	source := func(sessionID string) (int, int, bool) {
		once.Do(func() { close(inPaneStart) })
		<-letGo
		_ = m.GetSessionByID(sessionID)
		return 0, 0, false
	}
	m.cellSource.Store(&source)

	sess, err := m.CreateSession("listed", &SessionConfig{}, 80, 24)
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	var wg sync.WaitGroup
	wg.Go(func() {
		if _, err := sess.CreatePTY("pane", 80, 24, nil); err != nil {
			t.Errorf("CreatePTY: %v", err)
		}
	})
	select {
	case <-inPaneStart:
	case <-time.After(20 * time.Second * testDeadlineScale):
		t.Fatal("the pane start never asked for the cell size")
	}

	wg.Go(func() { _ = m.ListSessions() })
	stagedUntil(func() bool {
		if m.mu.TryLock() {
			m.mu.Unlock()
			return false
		}
		return true
	})

	created := make(chan struct{})
	wg.Go(func() {
		defer close(created)
		if _, err := m.CreateSession("other", &SessionConfig{}, 80, 24); err != nil {
			t.Errorf("CreateSession: %v", err)
		}
	})
	stagedUntil(func() bool {
		select {
		case <-created:
			return true
		default:
		}
		if m.mu.TryRLock() {
			m.mu.RUnlock()
			return false
		}
		return true
	})

	close(letGo)
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second * testDeadlineScale):
		_ = pprof.Lookup("goroutine").WriteTo(os.Stderr, 1)
		t.Fatal("the pane start, the listing and the session create wait on each other: the manager is locked for good")
	}
	m.Shutdown()
}

func stagedUntil(reached func() bool) {
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) && !reached() {
		time.Sleep(time.Millisecond)
	}
}
