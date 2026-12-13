package session

import (
	"testing"
	"time"
)

// TestDaemonStopJoinsItsMonitors writes a value the agent monitor reads, right
// after Stop. Under -race this fails while Stop returns before the monitor
// goroutines end.
func TestDaemonStopJoinsItsMonitors(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	d, _ := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: 50 * time.Millisecond})
	d.Stop()
	prev := agentDetectQuietBound
	agentDetectQuietBound = prev + time.Second
	agentDetectQuietBound = prev
}
