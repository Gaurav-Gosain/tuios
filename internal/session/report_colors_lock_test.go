package session

import (
	"sync"
	"testing"
	"time"
)

// TestThemeChangeDoesNotLockAPaneThatReportsAMark changes the pane colours while a pane's emulator
// works, and then reads the session from that emulator, as it does for the shell mark of a failed
// command.
//
// NEGATIVE CONTROL: with applyReportColors giving the colours to the panes under ptysMu, the two
// wait on each other for good, and every request to the daemon hangs with them.
func TestThemeChangeDoesNotLockAPaneThatReportsAMark(t *testing.T) {
	t.Cleanup(useResurrectionDir(t.TempDir()))
	m := NewManager()
	sess, err := m.CreateSession("colours", &SessionConfig{}, 80, 24)
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	pty, err := sess.CreatePTY("pane", 80, 24, nil)
	if err != nil {
		t.Fatalf("CreatePTY: %v", err)
	}

	pty.terminalMu.Lock()
	var wg sync.WaitGroup
	wg.Go(func() { sess.applyReportColors("#101010", "#e0e0e0", "") })
	stagedUntil(func() bool {
		if !sess.ptysMu.TryRLock() {
			return false
		}
		defer sess.ptysMu.RUnlock()
		return sess.reportFgHex == "#e0e0e0"
	})

	read := make(chan struct{})
	go func() {
		_ = sess.GetState()
		close(read)
	}()
	select {
	case <-read:
	case <-time.After(5 * time.Second * testDeadlineScale):
		t.Error("the emulator of a pane cannot read the session while a theme change waits for that pane")
	}
	pty.terminalMu.Unlock()
	wg.Wait()
	m.Shutdown()
}
