package app

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"tuios.dev/vt"
)

func TestRailPaneFocusedFastComposeDuringFlood(t *testing.T) {
	m := newNarrowOS(t, 120, 40)
	m.Settings.SidebarEnabled = true
	m.Settings.SidebarSections = "pane"
	m.UserConfig = &config.UserConfig{}
	m.UserConfig.Appearance.Sidebar.Pane.Command = "sh"
	m.railPaneView.cols = 30
	m.railPaneView.rows = 10
	m.railPaneView.configured = true

	rail := &terminal.Window{
		ID:         "win-rail-1",
		Workspace:  900,
		Rail:       "sh",
		Width:      32,
		Height:     12,
		Terminal:   vt.NewEmulator(30, 10),
		DaemonMode: true,
	}
	flood := &terminal.Window{
		ID:         "win-flood-1",
		Workspace:  m.CurrentWorkspace,
		Width:      60,
		Height:     20,
		Terminal:   vt.NewEmulator(58, 18),
		DaemonMode: true,
	}
	m.Windows = []*terminal.Window{flood, rail}
	m.FocusedWindow = 0
	if !m.FocusRailPane() {
		t.Fatal("failed to focus rail pane")
	}

	now := time.Now()
	m.frameRate.lastCompose = now
	m.frameRate.lastAnswered = now
	rail.HasNewOutput.Store(true)

	_, changed, _ := m.takePaneOutput(now.Add(2 * time.Millisecond))
	if !changed {
		t.Fatal("focused rail pane output did not compose immediately during answerWindow")
	}
}
