package session

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/herdrplugin"
)

func TestPluginUpgradeHoldsOnlyActions(t *testing.T) {
	d := &Daemon{}
	h := newPluginHost(d, config.PluginsConfig{})
	defer h.stop()
	start := func(action, event string) {
		t.Helper()
		_, err := h.runner.Start(herdrplugin.Job{
			Plugin:   &herdrplugin.Plugin{PluginID: "test.ci", PluginRoot: t.TempDir()},
			ActionID: action, Event: event, Command: []string{"sleep", "60"},
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	start("", "pane.focused")
	start("", "startup")
	if what := d.pipes.first(); what != "" {
		t.Errorf("background commands hold the upgrade: %s", what)
	}
	start("publish", "")
	if what := d.pipes.first(); !strings.Contains(what, "test.ci") || !strings.Contains(what, "publish") {
		t.Errorf("missing plugin or action: %s", what)
	}
}
