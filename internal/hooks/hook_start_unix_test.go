//go:build unix

package hooks

import (
	"context"
	"os/exec"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/childproc"
)

// TestHookWaitsForPriority gives the first program in the hook a chance
// to finish while the daemon still has not set the shell's priority.
func TestHookWaitsForPriority(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	cmd := childproc.CommandContext(ctx, "sh", "-c", "sh -c 'exit 42'")
	done := make(chan error, 1)
	err := startHookShell(cmd, func(cmd *exec.Cmd) error {
		if err := cmd.Start(); err != nil {
			return err
		}
		go func() { done <- cmd.Wait() }()
		select {
		case err := <-done:
			t.Fatalf("the hook ended before its priority was set: %v", err)
		case <-time.After(100 * time.Millisecond):
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; cmd.ProcessState.ExitCode() != 42 {
		t.Fatalf("the hook did not return its own status: %v", err)
	}
}
