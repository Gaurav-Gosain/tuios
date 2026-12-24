package session

import (
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestUpgradeWaitsForABriefConfigLock(t *testing.T) {
	d := NewDaemon(&DaemonConfig{})
	d.configMu.Lock()
	go func() {
		time.Sleep(80 * time.Millisecond)
		d.configMu.Unlock()
	}()
	if !d.requiredSavesReady(time.Now().Add(saveReplyWait)) {
		t.Fatal("the upgrade was refused while the config was locked for 80 ms")
	}
	d.configMu.Lock()
	defer d.configMu.Unlock()
	began := time.Now()
	if d.requiredSavesReady(began.Add(100*time.Millisecond)) || time.Since(began) > time.Second {
		t.Fatal("a config lock that stays did not refuse the upgrade in time")
	}
}

func TestUpgradeWaitsForASaveThatStartsMeanwhile(t *testing.T) {
	d := NewDaemon(&DaemonConfig{})
	path := filepath.Join(t.TempDir(), "file")
	var again atomic.Bool
	again.Store(true)
	first := &d.access.file
	last := &d.agents.deliveries.file
	first.write = func(string, []byte) error { time.Sleep(20 * time.Millisecond); return nil }
	last.write = func(string, []byte) error {
		if again.CompareAndSwap(true, false) {
			first.save(path, []byte("b"))
		}
		time.Sleep(20 * time.Millisecond)
		return nil
	}
	first.save(path, []byte("a"))
	last.save(path, []byte("c"))
	time.Sleep(5 * time.Millisecond)
	for range 3 {
		if !d.waitForSaves(time.Now().Add(saveReplyWait)) {
			t.Fatal("the upgrade was refused because a new save started")
		}
		again.Store(true)
		last.save(path, []byte("d"))
	}
}
