package sidebar

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func dockWith(custom map[string]config.DockCustomConfig, names ...string) config.DockConfig {
	return config.DockConfig{Right: &names, Custom: custom}
}

func waitFor(tt *ui.Tester, ok func() bool) {
	deadline := time.Now().Add(5 * time.Second)
	for !ok() && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
		tt.Frame()
	}
}

// TestDockCellsShowTheirCommandsText checks that each custom dock
// component shows a cell with its output, and that a cell goes when the
// settings drop it.
func TestDockCellsShowTheirCommandsText(t *testing.T) {
	st, _ := newStore(2)
	dock := ui.NewSignalFunc(dockWith(map[string]config.DockCustomConfig{
		"cpu":   {Command: "printf 'cpu 12%%'"},
		"empty": {Command: "true"},
		"mem":   {Command: "printf 'mem 3G'"},
	}, "clock", "custom/cpu", "custom/empty", "custom/mem"), func(a, b config.DockConfig) bool { return false })
	tt, _ := sidebarTester(t, st, Options{Dock: dock.Get})
	waitFor(tt, func() bool { return tt.HasText("cpu 12%") && tt.HasText("mem 3G") })
	if !tt.HasText("cpu 12%") || !tt.HasText("mem 3G") {
		t.Fatalf("no dock cells: %q", tt.Texts())
	}
	c, _ := tt.Find("cpu 12%")
	m, _ := tt.Find("mem 3G")
	if c.Y != m.Y || c.X >= m.X {
		t.Errorf("cells not in a row in order: %v %v", c, m)
	}
	dock.Set(dockWith(map[string]config.DockCustomConfig{"mem": {Command: "printf 'mem 3G'"}}, "custom/mem"))
	waitFor(tt, func() bool { return !tt.HasText("cpu 12%") && tt.HasText("mem 3G") })
	if tt.HasText("cpu 12%") || !tt.HasText("mem 3G") {
		t.Errorf("cells do not follow the settings: %q", tt.Texts())
	}
	dock.Set(config.DockConfig{})
	tt.Frame()
	if tt.HasText("mem 3G") {
		t.Errorf("a cell stays with no dock components: %q", tt.Texts())
	}
}

// TestDockCellClickRunsItsCommand checks that a click runs on-click and
// that a failure shows a message with the last line of its output.
func TestDockCellClickRunsItsCommand(t *testing.T) {
	st, _ := newStore(2)
	var notes []string
	dock := func() config.DockConfig {
		return dockWith(map[string]config.DockCustomConfig{
			"vpn": {Command: "printf 'vpn off'", OnClick: "echo no route >&2; exit 3"},
		}, "custom/vpn")
	}
	tt, _ := sidebarTester(t, st, Options{Dock: dock, Notify: func(s string) { notes = append(notes, s) }})
	waitFor(tt, func() bool { return tt.HasText("vpn off") })
	if err := tt.Click("vpn off"); err != nil {
		t.Fatal(err)
	}
	waitFor(tt, func() bool { return len(notes) > 0 })
	if !slices.ContainsFunc(notes, func(n string) bool { return strings.Contains(n, "vpn") && strings.Contains(n, "no route") }) {
		t.Errorf("no failure message: %q", notes)
	}
}
