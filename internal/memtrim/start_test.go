package memtrim

import (
	"runtime/metrics"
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
			HoldForStart()
			if got := gcPercent(); got != before {
				t.Errorf("GC percent %d with %s set, want %d", got, name, before)
			}
		})
	}
}
