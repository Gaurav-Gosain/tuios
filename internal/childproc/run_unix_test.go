//go:build unix

package childproc

import (
	"bytes"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// TestRunGoesByTheExitStatus: the output of a program stays open after it
// ended, as it looks when the machine stood still at that moment. Run gives the
// exit status and all output, and cmd.Run gives an error for the same program.
func TestRunGoesByTheExitStatus(t *testing.T) {
	const delay = 200 * time.Millisecond
	big := strings.Repeat("0123456789abcdef", 1<<14)
	for name, c := range map[string]struct {
		script string
		code   int
	}{
		"ends well": {"cat; echo note >&2; sleep 20 & exit 0", 0},
		"fails":     {"cat; echo note >&2; sleep 20 & exit 3", 3},
	} {
		t.Run(name, func(t *testing.T) {
			run := func(with func(*exec.Cmd) error) (string, string, error) {
				var stdout, stderr bytes.Buffer
				cmd := CommandContext(t.Context(), "sh", "-c", c.script)
				OwnGroup(cmd)
				cmd.WaitDelay = delay
				cmd.Stdin, cmd.Stdout, cmd.Stderr = strings.NewReader(big), &stdout, &stderr
				err := with(cmd)
				KillGroup(cmd)
				return stdout.String(), stderr.String(), err
			}
			start := time.Now()
			stdout, stderr, err := run(func(cmd *exec.Cmd) error { return runWithin(cmd, delay) })
			if took := time.Since(start); took > 10*time.Second {
				t.Errorf("Run waited %s for a program that had ended", took)
			}
			code := 0
			if exit, ok := errors.AsType[*exec.ExitError](err); ok {
				code = exit.ExitCode()
			} else if err != nil {
				t.Errorf("Run gave %v", err)
			}
			if code != c.code || stdout != big || stderr != "note\n" {
				t.Errorf("Run gave status %d, %d bytes and %q, want %d, %d bytes and the note", code, len(stdout), stderr, c.code, len(big))
			}
			if _, _, err := run((*exec.Cmd).Run); c.code == 0 && !errors.Is(err, exec.ErrWaitDelay) {
				t.Errorf("cmd.Run gave %v, so this proves less", err)
			}
		})
	}
}
