package session

import (
	"bytes"
	"os"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func waitForSavedState(name string, within time.Duration) bool {
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(testStatePath(name)); err == nil {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

// TestAStructuralChangeReachesDiskWithoutWaitingForTheBlindTick is the SIGKILL
// window. Saving used to be a blind 30s ticker with nothing driving it, so a
// session created 5 seconds before a SIGKILL was not merely stale, it was lost
// entirely: no state file had ever been written for it.
func TestAStructuralChangeReachesDiskWithoutWaitingForTheBlindTick(t *testing.T) {
	tmpDir := t.TempDir()
	defer useResurrectionDir(tmpDir)()

	state := &SessionState{Name: "young", Windows: []WindowState{{ID: "w1"}}}
	var dirty wakeLatch
	var stale staleSave
	dirty.Set()
	stop := StartPeriodicSave(func() *SessionState { return state }, &dirty, &stale, nil)
	defer stop()

	if !waitForSavedState("young", resurrectionDirtyInterval*3) {
		t.Fatalf("a changed session had not reached disk after %v; the blind tick is %v away",
			resurrectionDirtyInterval*3, resurrectionInterval)
	}
	if resurrectionDirtyInterval >= resurrectionInterval {
		t.Errorf("the dirty poll (%v) is no faster than the blind tick (%v), so it narrows nothing",
			resurrectionDirtyInterval, resurrectionInterval)
	}
}

// TestAnIdleSessionDoesNotWakeTheSaver is the other half of the bargain: an
// idle session costs nothing. Nothing raised a latch, so after its first look
// the saver writes nothing and arms no timer. The saver used to poll the dirty
// flag every resurrectionDirtyInterval for ever, which this counts as 3 wakes
// in the window, and write the same state every resurrectionInterval.
//
// A raised latch still reaches disk: the second half raises dirty after the
// idle window and waits for the write.
func TestAnIdleSessionDoesNotWakeTheSaver(t *testing.T) {
	tmpDir := t.TempDir()
	defer useResurrectionDir(tmpDir)()

	synctest.Test(t, func(t *testing.T) {
		state := &SessionState{Name: "idle", Windows: []WindowState{{ID: "w1"}}}
		var dirty wakeLatch
		var stale staleSave
		var wakes atomic.Int64
		stop := StartPeriodicSave(func() *SessionState { return state }, &dirty, &stale, &wakes)
		defer stop()

		time.Sleep(resurrectionDirtyInterval*4 + resurrectionDirtyInterval/2)
		synctest.Wait()
		if _, err := os.Stat(testStatePath("idle")); !os.IsNotExist(err) {
			t.Errorf("expected no file for the idle session, got %v", err)
		}
		if n := wakes.Load(); n > 1 {
			t.Errorf("the saver woke %d times over an idle session, want at most the first look", n)
		}

		dirty.Set()
		synctest.Wait()
		time.Sleep(resurrectionDirtyInterval)
		synctest.Wait()
		if _, err := os.Stat(testStatePath("idle")); err != nil {
			t.Fatalf("the saver did not write the changed session: %v", err)
		}
	})
}

// TestSessionMutationsMarkTheStateDirty pins the wiring: the saver only helps if
// the operations that change a session actually raise the flag it reads.
func TestSessionMutationsMarkTheStateDirty(t *testing.T) {
	tmpDir := t.TempDir()
	t.Cleanup(useResurrectionDir(tmpDir))

	sess := newTestSession(t)

	take := func() bool { return sess.stateDirty.Take() }
	take()

	if err := sess.SetDisplayName("labelled"); err != nil {
		t.Fatalf("SetDisplayName: %v", err)
	}
	if !take() {
		t.Error("a daemon-side mutation did not mark the state dirty, so it waits for the blind tick")
	}

	sess.UpdateState(sess.GetState())
	if !take() {
		t.Error("a client state sync did not mark the state dirty")
	}

	sess.SetOption("k", "v")
	if !take() {
		t.Error("setting a session option did not mark the state dirty")
	}

	if take() {
		t.Error("the dirty mark was not consumed by reading it, so every poll would write")
	}

	st := sess.GetState()
	st.Windows = append(st.Windows, WindowState{ID: "w1", AgentHarness: "claude-code"})
	sess.UpdateState(st)
	_ = take()
	sess.saveStale.Take()
	if err := sess.SetDaemonWindowAgentState("w1", AgentStateWorking, "step 1"); err != nil {
		t.Fatalf("SetDaemonWindowAgentState step 1: %v", err)
	}
	if take() {
		t.Error("a transient agent state update marked stateDirty instead of saveStale")
	}
	if !sess.saveStale.Take() {
		t.Error("a transient agent state update did not mark saveStale")
	}
	if err := sess.SetDaemonWindowAgentState("w1", AgentStateDone, "finished"); err != nil {
		t.Fatalf("SetDaemonWindowAgentState done: %v", err)
	}
	if !take() {
		t.Error("a finished turn did not mark stateDirty")
	}
}

func TestSessionSaveKeepsThePaneHistoryDeadline(t *testing.T) {
	defer useResurrectionDir(t.TempDir())()
	synctest.Test(t, func(t *testing.T) {
		s, state := historyTestSession(t, "idle", ResolveHistoryPolicy(nil, 0, 0), map[string]string{"win": "one\r\n"})
		s.stateDirty.init()
		s.saveStale.init()
		var wakes atomic.Int64
		stop := startPeriodicSaveWith(resurrectionInterval, func() *SessionState { return state }, &s.stateDirty, &s.saveStale, &wakes, func(st *SessionState) error {
			s.saveHistory(st, false)
			return nil
		})
		defer stop()
		start := time.Now()
		advanceTo := func(at time.Duration) {
			time.Sleep(at - time.Since(start))
			synctest.Wait()
		}
		read := func() []byte {
			t.Helper()
			data, err := os.ReadFile(testHistoryPath("idle", "win"))
			if err != nil {
				t.Fatal(err)
			}
			return data
		}
		s.stateDirty.Set()
		advanceTo(2 * time.Second)
		first := read()
		advanceTo(3 * time.Second)
		writePane(s.ptys["pty-win"], "two\r\n")
		s.saveStale.Set()
		advanceTo(28 * time.Second)
		s.stateDirty.Set()
		advanceTo(30 * time.Second)
		if wakes.Load() != 2 || !bytes.Equal(first, read()) {
			t.Fatal("the session must save at 30s without rewriting the pane")
		}
		advanceTo(32*time.Second - time.Nanosecond)
		if !bytes.Equal(first, read()) {
			t.Fatal("the pane was written before its 30s interval ended")
		}
		advanceTo(32 * time.Second)
		if bytes.Equal(first, read()) {
			t.Fatal("the pane missed its retry at 32s")
		}
		advanceTo(90 * time.Second)
		if n := wakes.Load(); n != 3 {
			t.Fatalf("the saver woke %d times, want 3", n)
		}
	})
}
