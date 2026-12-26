package session

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestTransferRateIncludesSetupAndWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		j := &transferJob{started: time.Now(), state: transferRunning}
		synctest.Sleep(1500 * time.Millisecond)
		j.sample()
		synctest.Sleep(500 * time.Millisecond)
		j.ack(8 << 20)
		if got := j.row().Rate; got != 4<<20 {
			t.Errorf("after setup, got %v bytes per second, want %d", got, 4<<20)
		}
		synctest.Sleep(2 * time.Second)
		if got := j.row().Rate; got != 2<<20 {
			t.Errorf("while waiting for the next file, got %v bytes per second, want %d", got, 2<<20)
		}
		synctest.Sleep(2 * time.Second)
		if got := j.row().Rate; got != 0 {
			t.Errorf("the last sample is stale, got %v bytes per second", got)
		}
	})
}
