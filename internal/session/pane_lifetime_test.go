package session

import (
	"strings"
	"testing"
	"time"
)

func TestUpgradeWaitsForShortPaneStarts(t *testing.T) {
	d, _ := startTestDaemon(t)
	gate := &d.manager.paneLife
	gate.RLock()
	release := time.AfterFunc(120*time.Millisecond, gate.RUnlock)
	defer func() {
		if release.Stop() {
			gate.RUnlock()
		}
	}()
	r := &handoffRun{d: d}
	err := r.prepare()
	r.putBack()
	if err != nil && strings.Contains(err.Error(), "pane is starting") {
		t.Fatal(err)
	}
}

func TestUpgradeAbandonsLongPaneStart(t *testing.T) {
	gate := &NewManager().paneLife
	gate.RLock()
	start := time.Now()
	if gate.lockForUpgrade() || time.Since(start) > time.Second {
		t.Fatal("the upgrade did not time out")
	}
	gate.RUnlock()
	if !gate.TryLock() {
		t.Fatal("the timed out waiter still holds the gate")
	}
	gate.Unlock()
}
