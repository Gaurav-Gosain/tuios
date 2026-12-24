package tuie2e

import (
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

func changeDispatch(t *testing.T, base string, params map[string]any) {
	t.Helper()
	if _, err := callVerb(t, base, "set-task-dispatch", params); err != nil && !strings.Contains(err.Error(), "cannot confirm the save") {
		t.Fatal(err)
	}
}

// TestDaemonUpgradeWaitsForASlowDiskAndTakesKeys starts an upgrade while a
// save waits for a disk that needs 8 seconds for it. The upgrade waits, and
// what the person types meanwhile reaches the pane and the screen. Then the
// new daemon has the change that was still on its way to the disk.
func TestDaemonUpgradeWaitsForASlowDiskAndTakesKeys(t *testing.T) {
	requireReal(t, "live upgrade execs a new binary")
	base := t.TempDir()
	startHandoffDaemon(t, base, knob("fsync_ms=4000"))
	if out, err := tuiosCLI(t, base, "new", "slow", "--detach"); err != nil {
		t.Fatalf("create session: %v\n%s", err, out)
	}
	term := attachIn(t, base, "slow", startOpts{cols: 100, rows: 30})
	enterTerminalMode(t, term)
	img := helloImage(t, base)
	second := copyTuios(t)

	changeDispatch(t, base, map[string]any{"action": "pause"})
	done := make(chan error, 1)
	go func() {
		_, err := callVerb(t, base, "test-handoff", map[string]any{"binary": second})
		done <- err
	}()
	pause(t, "the upgrade has nothing on screen that says it waits for the disk", time.Second)
	if err := term.SendKeys("echo typed-$((40+2))-meanwhile", tuitest.Enter); err != nil {
		t.Fatal(err)
	}
	if err := term.WaitForText("typed-42-meanwhile", 3*time.Second); err != nil {
		t.Fatalf("ASSERTION: the pane took no keys while the upgrade waited for the disk: %v\n%s", err, term.Snapshot())
	}
	select {
	case err := <-done:
		t.Fatalf("the upgrade did not wait for the save, so this proves nothing: %v", err)
	default:
	}
	if err := <-done; err != nil {
		t.Fatalf("ASSERTION: the upgrade did not wait for the disk: %v", err)
	}
	awaitNewImage(t, base, img, 30*time.Second)
	if st := mustCall(t, base, "get-task-dispatch", map[string]any{}); st["paused"] != true {
		t.Errorf("ASSERTION: the new daemon lost the change that was being saved: %v", st)
	}
}

// TestKillServerOnASlowDiskLosesNothing stops the daemon while one save waits
// for the disk and a newer one waits for the first. The stop takes more than
// 10 seconds. kill-server says that it waits, and the next daemon has both.
func TestKillServerOnASlowDiskLosesNothing(t *testing.T) {
	requireReal(t, "stops a daemon process")
	base := t.TempDir()
	startHandoffDaemon(t, base, knob("fsync_ms=8000"))
	if out, err := tuiosCLI(t, base, "new", "slow", "--detach"); err != nil {
		t.Fatalf("create session: %v\n%s", err, out)
	}
	changeDispatch(t, base, map[string]any{"action": "pause"})
	changeDispatch(t, base, map[string]any{"action": "quiet", "quiet": "22:00-07:00"})
	began := time.Now()
	out, err := tuiosCLIRun(t, base, "kill-server")
	t.Logf("kill-server took %s:\n%s", time.Since(began).Round(time.Millisecond), out)
	if err != nil {
		t.Fatalf("ASSERTION: kill-server failed on a slow disk: %v\n%s", err, out)
	}
	if !strings.Contains(out, "A slow disk can cause this") || !strings.Contains(out, "Session state was saved") {
		t.Errorf("ASSERTION: kill-server does not say what happened:\n%s", out)
	}
	startHandoffDaemon(t, base)
	st := mustCall(t, base, "get-task-dispatch", map[string]any{})
	if st["paused"] != true || st["quiet"] != "22:00-07:00" {
		t.Errorf("ASSERTION: the next daemon lost a change: %v", st)
	}
}
