package main

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestDaemonStartChecksTheSocketWhenItAppears(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		changed := make(chan struct{}, 2)
		start := time.Now()
		ready := 34 * time.Millisecond
		time.AfterFunc(2*time.Millisecond, func() { changed <- struct{}{} })
		time.AfterFunc(ready, func() { changed <- struct{}{} })
		probes := 0
		err := waitForDaemonStart(nil, changed, func(time.Duration) (bool, error) {
			probes++
			return time.Since(start) >= ready, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if elapsed := time.Since(start); elapsed != ready {
			t.Errorf("the socket was ready at %v, the client returned at %v after %d probes", ready, elapsed, probes)
		}
	})
}

func TestDaemonStartStillChecksTheSocketWithoutAnEvent(t *testing.T) {
	for _, watching := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			var changed chan struct{}
			if watching {
				changed = make(chan struct{})
			}
			start := time.Now()
			ready := 34 * time.Millisecond
			err := waitForDaemonStart(nil, changed, func(time.Duration) (bool, error) {
				return time.Since(start) >= ready, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if elapsed := time.Since(start); elapsed > ready+50*time.Millisecond {
				t.Errorf("the client took %v to find the socket", elapsed)
			}
		})
	}
}
