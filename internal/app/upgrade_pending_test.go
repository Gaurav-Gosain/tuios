package app

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestPendingFollowTakesLatestUpgrade(t *testing.T) {
	m := &OS{followUpgrades: true, IsDaemonSession: true, Client: ClientLocal, SessionName: "work", DaemonClient: session.NewTUIClient()}
	defer m.signalStop()
	m.ShowCommandPalette = true
	m.followFound(&followTarget{version: "v1.1.0", binary: "first"})
	if m.follow == nil {
		t.Fatal("first upgrade was ignored")
	}
	first := m.follow.gen
	if m.findLocalUpgrade(1) == nil {
		t.Error("the second reconnect does not check the local daemon")
	}
	m.followFound(&followTarget{version: "v1.2.0", binary: "second"})
	m.followFound(&followTarget{version: "v1.1.0", binary: "first"})
	if m.follow == nil || m.follow.target.binary != "second" {
		t.Fatal("did not retain the newest upgrade")
	}
	if m.follow.gen == first || m.handleFollowTick(followTickMsg{gen: first}) != nil {
		t.Error("the first timer is still active")
	}
	if m.followQuiet(time.Now()) {
		t.Error("a dialog should defer both upgrades")
	}
}
