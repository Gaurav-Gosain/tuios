package session

import (
	"testing"
	"testing/synctest"
	"time"
)

// TestCopyRateIncludesQuietTime measures confirmed writes against the clock
// on the transfer list, including setup, a stalled link and a burst on resume.
func TestCopyRateIncludesQuietTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const mib = 1 << 20
		j := &transferJob{started: time.Now(), state: transferRunning}
		check := func(when string, want float64) {
			t.Helper()
			if got := j.row().Rate / mib; got != want {
				t.Errorf("%s: got %.3f MiB/s, want %.3f", when, got, want)
			}
		}
		synctest.Sleep(1500 * time.Millisecond)
		j.done.Store(48 * mib)
		j.sample()
		synctest.Sleep(500 * time.Millisecond)
		j.ack(10 * mib)
		check("after setup", 5)
		synctest.Sleep(100 * time.Millisecond)
		j.ack(2 * mib)
		check("within the same sample", 12/2.1)
		synctest.Sleep(900 * time.Millisecond)
		check("while waiting", 4)
		synctest.Sleep(7 * time.Second)
		check("stalled", 0)
		j.ack(2 * mib)
		synctest.Sleep(500 * time.Millisecond)
		j.ack(8 * mib)
		check("after a burst", 2)
		synctest.Sleep(4500 * time.Millisecond)
		j.ack(7 * mib)
		check("five seconds after the first burst", 3)
	})
}
