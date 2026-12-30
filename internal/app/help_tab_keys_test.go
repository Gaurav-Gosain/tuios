package app

import (
	"slices"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestHelpUsesTabKeys(t *testing.T) {
	m := dockTabTestOS(t, 3, 1, 3, 4)
	m.Settings.Simple = true
	m.HelpSearchMode = true
	cfg := config.DefaultConfig()
	off := false
	cfg.Keybindings.WindowMode = &off
	cfg.Keybindings.LeaderKey = "ctrl+a"
	m.Settings.LeaderKey = cfg.Keybindings.LeaderKey
	cfg.Keybindings.PrefixMode["prefix_workspace"] = []string{"f8"}
	cfg.Keybindings.WorkspacePrefix["workspace_prefix_switch_4"] = []string{"f6"}
	m.KeybindRegistry = config.NewKeybindRegistry(cfg)
	find := func(query string) []HelpBinding {
		m.SetHelpSearchQuery(query)
		return SearchBindings(query, m.HelpCategories())
	}
	want := func(query, key string) {
		t.Helper()
		got := find(query)
		if len(got) == 0 || !slices.Contains(got[0].Keys, key) {
			t.Errorf("%q needs %q first, got %v", query, key, got[:min(2, len(got))])
		}
	}
	want("next tab", "ctrl+a f8 f6")
	want("previous tab", "ctrl+a f8 1")
	want("new tab", "ctrl+a f8 2")
	want("ctrl+a f8 2", "ctrl+a f8 2")
	want("ctrl+a k", "ctrl+a k")
	want("ctrl+a enter", "ctrl+a enter")
	want("new workspace", "ctrl+a f8 2")
	want("next workspace", "ctrl+a f8 f6")
	want("switch tab", "ctrl+a W")
	for _, row := range find("ctrl+a W") {
		if row.Category == "Tabs" {
			t.Error("an exact key search repeats the workspace switcher")
		}
	}
	m.CurrentWorkspace = 4
	want("next tab", "ctrl+a f8 1")
	m.pendingWorkspaceOrder = []int{3, 4, 1}
	want("previous tab", "ctrl+a f8 3")
	m.Windows = m.Windows[:1]
	m.CurrentWorkspace = 1
	want("next tab", "ctrl+a f8 2")
	want("previous tab", "ctrl+a f8 2")
	m.NumWorkspaces = 1
	for _, row := range find("new tab") {
		if row.Category == "Tabs" && row.Description == "New tab 2" {
			t.Error("a full strip has no free tab")
		}
	}
	m.NumWorkspaces = 9
	cfg.Keybindings.PrefixMode["prefix_workspace"] = nil
	m.KeybindRegistry = config.NewKeybindRegistry(cfg)
	for _, row := range find("new tab") {
		if slices.Contains(row.Keys, "ctrl+a w 2") || slices.Contains(row.Keys, "ctrl+a f8 2") {
			t.Errorf("the shortcut needs a working prefix: %v", row)
		}
	}
}
