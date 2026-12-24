package main

import (
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestTakenHostSharesOneDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		unavailable := errors.New("host unavailable")
		attempts := 0
		err := retryTakenHost(func(deadline time.Time) error {
			attempts++
			if attempts == 1 {
				time.Sleep(9 * time.Second)
			} else {
				time.Sleep(time.Until(deadline))
			}
			return unavailable
		}, func() bool { return true })
		if !errors.Is(err, unavailable) || attempts != 2 || time.Since(start) != takenHostBudget {
			t.Fatalf("after %v: %d attempts, %v", time.Since(start), attempts, err)
		}
	})
}

func TestTakenHostDoesNotRetryAfterAdoption(t *testing.T) {
	attempts := 0
	closed := errors.New("client ended")
	err := retryTakenHost(func(time.Time) error { attempts++; return closed }, func() bool { return false })
	if attempts != 1 || !errors.Is(err, closed) {
		t.Fatalf("got %d attempts and %v", attempts, err)
	}
}
