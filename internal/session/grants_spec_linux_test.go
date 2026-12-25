//go:build spec && linux

package session

import (
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"
)

func inStoppedTime(t *testing.T, test func(*testing.T)) {
	sharedMuxOnce.Do(func() {})
	mux := sharedMuxInst
	sharedMuxInst = nil
	defer func() {
		if sharedMuxInst = mux; mux == nil {
			sharedMuxOnce = sync.Once{}
		}
	}()
	synctest.Test(t, test)
}

func realSleep(d time.Duration) {
	ts := syscall.NsecToTimespec(int64(d))
	_ = syscall.Nanosleep(&ts, nil)
}
