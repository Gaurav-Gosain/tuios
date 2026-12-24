package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

// TestAMessageMovesNothingInTheDock: the workspace strip, the clock and each
// minimized pane that shows stay in their columns while a message is there. The
// message says in words what is wrong, and covers the names of minimized panes
// when it has no room beside them.
func TestAMessageMovesNothingInTheDock(t *testing.T) {
	messages := map[string]string{"warning": "Folder is full", "error": "The file already exists. Choose another name.", "info": "Tiling on"}
	for _, clock := range []bool{false, true} {
		for _, minimized := range []int{0, 1, 2, 5} {
			for _, workspaces := range []int{1, 3, 6} {
				for _, position := range []string{"top", "bottom"} {
					for _, width := range []int{60, 72, 80, 100, 120} {
						name := fmt.Sprintf("clock %v, %d panes, %d workspaces, %s, %d", clock, minimized, workspaces, position, width)
						m := dockCrowdedOS(t, width, workspaces, minimized)
						m.UserConfig = config.DefaultConfig()
						m.Settings.DockbarPosition = position
						if clock {
							m.UserConfig.Dock.Center = &[]string{"clock", "windows"}
							m.UserConfig.Dock.Clock.Format = "CLOCK"
							m.Settings.ShowClock, m.Settings.HideClock = true, false
						}
						before := dockRow(t, m)
						strip, items := slices.Clone(m.dockWorkspaceHits), slices.Clone(m.dockItemHits)
						for _, kind := range []string{"info", "warning", "error"} {
							m.Notifications = nil
							m.ShowNotification(messages[kind], kind, m.Settings.NotificationDuration)
							during := dockRow(t, m)
							show := fmt.Sprintf("%s, %s\n|%s|\n|%s|", name, kind, before, during)
							t.Log(show)
							if !slices.Equal(strip, m.dockWorkspaceHits) {
								t.Errorf("the workspace strip moved: %s", show)
							}
							for i, h := range m.dockItemHits {
								if h != items[i] {
									t.Errorf("a minimized pane moved: %s", show)
								}
							}
							if clock && strings.Contains(before, "CLOCK") {
								a, _, _ := strings.Cut(before, "CLOCK")
								if b, _, ok := strings.Cut(during, "CLOCK"); !ok || ansi.StringWidth(a) != ansi.StringWidth(b) {
									t.Errorf("the clock moved: %s", show)
								}
							}
							start := strings.Join(strings.Fields(messages[kind])[:2], " ")
							if !strings.Contains(during, messages[kind]) && (!strings.Contains(during, start) || !strings.Contains(during, "more")) {
								t.Errorf("the message has no words: %s", show)
							}
						}
						m.Notifications = nil
						if after := dockRow(t, m); after != before {
							t.Errorf("the dock changed after the message: %s\n|%s|\n|%s|", name, before, after)
						}
					}
				}
			}
		}
	}
}
