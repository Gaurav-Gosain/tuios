package app

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

func TestFollowWaitsForPointerRelease(t *testing.T) {
	for _, tc := range []struct {
		name  string
		start func(*OS)
	}{
		{"guest capture", func(m *OS) { m.PointerCaptureOwner = "pane" }},
		{"sidebar edge", func(m *OS) { m.SidebarEdge.Active = true }},
		{"drag and drop", func(m *OS) { m.dndDrag = &dndDrag{phase: dndStarted} }},
		{"control click", func(m *OS) { m.CtrlDragPending = true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &OS{SessionName: "work", Settings: config.Global}
			now := time.Now()
			if !m.followQuiet(now) {
				t.Fatal("the idle window was not ready")
			}
			tc.start(m)
			if m.followQuiet(now) {
				t.Error("the window can restart before the release")
			}
		})
	}
}

// TestARefusedWindowWaitsForTheSelection: the upgraded daemon speaks another
// protocol, so this window cannot attach again. A selection, a palette and a
// draft are still on the screen, and the window must not end under them.
func TestARefusedWindowWaitsForTheSelection(t *testing.T) {
	m := newTestOS(newTestWindow(t, "one", 60, 14))
	m.SessionName, m.IsDaemonSession, m.Client, m.followUpgrades = "work", true, ClientLocal, true
	m.ShowCommandPalette = true
	m.transfers.rows = []session.TransferRow{{State: "running"}}
	m.Windows[0].EnterCopyMode()
	m.Windows[0].CopyMode.State = terminal.CopyModeVisualChar
	m.daemonReconnect = &daemonReconnect{gen: 2}
	m.handleDaemonReconnectResult(daemonReconnectResultMsg{gen: 2, err: &session.ProtocolMismatchError{},
		follow: &followTarget{binary: "new", version: "v2.0.0", seamless: true}})
	if m.UpgradeExec != nil {
		t.Fatal("the window ended with a selection and a palette open")
	}
	step := func() bool {
		t.Helper()
		m.lastActivity = time.Time{}
		if m.follow == nil {
			t.Fatal("the window gave up its change of build")
		}
		m.handleFollowTick(followTickMsg{gen: m.follow.gen})
		return m.followReady(m.follow)
	}
	if step() {
		t.Fatal("ready with a selection and a palette open")
	}
	m.ShowCommandPalette = false
	if step() {
		t.Fatal("ready with a selection")
	}
	m.Windows[0].ExitCopyMode()
	m.lastActivity = time.Time{}
	m.handleFollowTick(followTickMsg{gen: m.follow.gen})
	if m.UpgradeExec == nil {
		t.Fatal("not ready, although only the lost daemon can end the transfer that is left")
	}
}

func TestFollowWaitsForTransfer(t *testing.T) {
	m := &OS{SessionName: "work", Settings: config.Global}
	m.transfers.rows = []session.TransferRow{{State: "running"}}
	if m.followQuiet(time.Now()) {
		t.Fatal("the window can restart during a transfer")
	}
	m.transfers.rows[0].State = "done"
	if !m.followQuiet(time.Now()) {
		t.Fatal("a completed transfer still blocks the restart")
	}
}
