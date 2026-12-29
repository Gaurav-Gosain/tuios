package session

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestResumeWaitsForQuietAfterClockStep(t *testing.T) {
	for _, step := range []time.Duration{-time.Hour, time.Hour} {
		t.Run(step.String(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p := &PTY{}
				start := time.Now()
				p.outputTick.Store(quietTick(start))
				p.lastOutput.Store(start.Add(step).UnixNano())
				if p.readPrompt().takesLine(p) {
					t.Error("The prompt accepts a command immediately after output.")
				}
				ready := waitShellPrompt(t.Context(), p, start.Add(time.Second), resumeShellQuiet)
				if elapsed := time.Since(start); !ready || elapsed < resumeShellQuiet || elapsed > resumeShellQuiet+resumePromptPoll {
					t.Fatalf("The shell is ready=%v after %v. Expected readiness after %v.", ready, elapsed, resumeShellQuiet)
				}
			})
		})
	}
}
