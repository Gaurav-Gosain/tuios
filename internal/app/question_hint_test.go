package app_test

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/apptest"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestQuestionLeavesWorkspaceTabsVisible(t *testing.T) {
	for _, preset := range config.Presets() {
		t.Run(preset, func(t *testing.T) {
			f := apptest.New(t, apptest.Size(80, 24), apptest.Workspaces(map[int]int{1: 1, 2: 1, 3: 1}), apptest.Config(func(c *config.UserConfig) {
				off := false
				c.Notifications.Agent.Notify = &off
				c.Keybindings = config.DefaultKeybindingsFor(preset)
				c.Keybindings.Preset = preset
				if preset == config.PresetTuios {
					c.Keybindings.LeaderKey = "ctrl+a"
				}
			}))
			f.M.Inbox.Items = []session.AttentionItem{{ID: "q", Kind: session.AttentionAsk, Session: "remote", RequestID: "paint", Summary: strings.Repeat("color ", 30)}}
			f.Send(app.InboxAlertDueMsg{IDs: []string{"q"}})
			dock := f.Screen()[0]
			keys := config.PressesByAction(f.M.KeybindRegistry)["prefix_inbox"]
			if len(keys) > 0 && !strings.Contains(dock, "Inbox "+keys[0]) {
				t.Fatal(dock)
			}
			for ws, label := range []string{" 1 ", " 2 ", " 3 "} {
				x := strings.Index(dock, label)
				if x < 0 || f.M.DockWorkspacePillAt(len([]rune(dock[:x]))+1, 0) != ws+1 {
					t.Fatalf("workspace %d is missing or covered: %s", ws+1, dock)
				}
			}
		})
	}
}
