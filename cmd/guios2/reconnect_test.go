//go:build linux || darwin

package main

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/slot"
	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestPaneCacheAfterDisconnect(t *testing.T) {
	a := newApp(appOptions{Prefs: testPrefs(), Config: config.DefaultConfig(), LocalName: "Local", Quit: func() {}})
	defer slot.Register(slot.Terminal, nil)
	defer slot.Register(slot.Browser, nil)
	old := a.panes.Pane("restored")
	a.Detach()
	if a.panes.Pane("restored") == old {
		t.Error("the restored pane still uses the old connection")
	}
}
