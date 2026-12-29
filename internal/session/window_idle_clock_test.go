package session

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestWindowIdleAfterClockStep(t *testing.T) {
	for _, step := range []time.Duration{-time.Hour, time.Hour} {
		t.Run(step.String(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := &Daemon{events: newEventHub()}
				p := &PTY{ID: "clock"}
				start := time.Now()
				deadline := make(chan struct{})
				timer := time.AfterFunc(3*time.Second, func() { close(deadline) })
				defer timer.Stop()
				go func() {
					time.Sleep(500 * time.Millisecond)
					now := time.Now()
					p.outputTick.Store(quietTick(now))
					p.lastOutput.Store(now.Add(step).UnixNano())
				}()
				_, err := d.waitWindowIdle(&Session{}, p, "window", 1000, deadline)
				if elapsed := time.Since(start); err != nil || elapsed != 1500*time.Millisecond {
					t.Fatalf("The idle wait ended after %v. Expected 1.5 seconds. Error %v", elapsed, err)
				}
			})
		})
	}
}
