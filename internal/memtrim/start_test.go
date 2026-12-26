package memtrim

import (
	"runtime"
	"runtime/metrics"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func gcPercent() uint64 {
	s := []metrics.Sample{{Name: "/gc/gogc:percent"}}
	metrics.Read(s)
	return s[0].Value.Uint64()
}

// TestHoldForStartEnds holds the late first collection to the start of a
// client: a limit that stayed would let the heap of an attached client grow.
func TestHoldForStartEnds(t *testing.T) {
	t.Setenv("GOGC", "")
	t.Setenv("GOMEMLIMIT", "")
	startHeld = sync.Once{}
	before := gcPercent()
	synctest.Test(t, func(t *testing.T) {
		HoldForStart()
		if got := gcPercent(); got != startGCPercent {
			t.Errorf("GC percent %d during the start, want %d", got, startGCPercent)
		}
		time.Sleep(startHold)
		synctest.Wait()
		if got := gcPercent(); got != before {
			t.Errorf("GC percent %d after the start, want %d", got, before)
		}
	})
}

// TestHoldForStartLeavesTheLimitOfThePerson keeps a GOGC or a GOMEMLIMIT that
// the person set.
func TestHoldForStartLeavesTheLimitOfThePerson(t *testing.T) {
	before := gcPercent()
	for _, name := range []string{"GOGC", "GOMEMLIMIT"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("GOGC", "")
			t.Setenv("GOMEMLIMIT", "")
			t.Setenv(name, "100")
			startHeld = sync.Once{}
			HoldForStart()
			if got := gcPercent(); got != before {
				t.Errorf("GC percent %d with %s set, want %d", got, name, before)
			}
		})
	}
}

// TestHoldForStartTwiceEnds holds that an attach that is tried again inside
// the first second leaves the normal percent behind.
func TestHoldForStartTwiceEnds(t *testing.T) {
	t.Setenv("GOGC", "")
	t.Setenv("GOMEMLIMIT", "")
	startHeld = sync.Once{}
	before := gcPercent()
	synctest.Test(t, func(t *testing.T) {
		HoldForStart()
		time.Sleep(startHold / 4)
		HoldForStart()
		time.Sleep(2 * startHold)
		synctest.Wait()
		if got := gcPercent(); got != before {
			t.Errorf("GC percent %d after two holds, want %d", got, before)
		}
	})
}

// TestHoldForStartEndsAtTheFirstCollection holds the heap of a large attach to
// the normal growth once the first 32 MB are used.
func TestHoldForStartEndsAtTheFirstCollection(t *testing.T) {
	t.Setenv("GOGC", "")
	t.Setenv("GOMEMLIMIT", "")
	startHeld = sync.Once{}
	before := gcPercent()
	began := time.Now()
	HoldForStart()
	runtime.GC()
	for gcPercent() != before && time.Since(began) < startHold/2 {
		time.Sleep(time.Millisecond)
	}
	if got := gcPercent(); got != before {
		t.Errorf("GC percent %d after the first collection, want %d", got, before)
	}
}

func TestHoldForStartAfterLargeHandover(t *testing.T) {
	t.Setenv("GOGC", "")
	t.Setenv("GOMEMLIMIT", "")
	startHeld = sync.Once{}
	t.Cleanup(runtime.GC)
	state := make([]byte, 16<<20)
	runtime.GC()
	before := gcPercent()
	HoldForStart()
	s := []metrics.Sample{{Name: "/gc/heap/goal:bytes"}}
	metrics.Read(s)
	if got := gcPercent(); got != before {
		t.Errorf("GC percent rose from %d to %d after a large handover, heap goal %d bytes", before, got, s[0].Value.Uint64())
	}
	runtime.KeepAlive(state)
}
