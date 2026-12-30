package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestHelpFindsFirstAgent(t *testing.T) {
	m := newNarrowOS(t, 80, 24)
	m.IsDaemonSession = true
	m.HelpSearchMode = true
	m.UserConfig.Keybindings.LeaderKey = "ctrl+a"
	m.UserConfig.Keybindings.Inbox[config.ActionInboxNewAgent] = []string{"f6"}
	m.KeybindRegistry = config.NewKeybindRegistry(m.UserConfig)
	screen := func() string {
		out, _ := m.RenderHelpMenu()
		return kitPlain(m, "help", out)
	}
	for _, query := range []string{"new agent", "start agent"} {
		m.SetHelpSearchQuery(query)
		got := screen()
		if !strings.Contains(got, "ctrl+a i f6") {
			t.Errorf("missing the full shortcut for %q:\n%s", query, got)
		}
	}
	m.IsDaemonSession = false
	if got := screen(); strings.Contains(got, "ctrl+a i f6") {
		t.Errorf("standalone still offers an agent:\n%s", got)
	}
	m.IsDaemonSession = true
	off := false
	m.UserConfig.Agents.Enabled = &off
	if got := screen(); strings.Contains(got, "ctrl+a i f6") {
		t.Errorf("disabled agents still appear:\n%s", got)
	}
	m.UserConfig.Agents.Enabled = nil
	m.UserConfig.Keybindings.Inbox[config.ActionInboxNewAgent] = nil
	m.KeybindRegistry = config.NewKeybindRegistry(m.UserConfig)
	m.SetHelpSearchQuery("new agent")
	got := screen()
	if !strings.Contains(got, "ctrl+a i") || !strings.Contains(got, "New agent button") || strings.Contains(got, "ctrl+a i f6") {
		t.Errorf("missing the button when the key is unbound:\n%s", got)
	}
}
