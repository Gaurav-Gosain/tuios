package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/charmbracelet/x/ansi"
)

func TestWelcomeSkipsLeaderAsSingleKey(t *testing.T) {
	m := newNarrowOS(t, 80, 24)
	kb := &m.UserConfig.Keybindings
	kb.LeaderKey = "ctrl+a"
	kb.PrefixMode["new_window"] = []string{"u"}
	for _, tc := range []struct {
		keys []string
		want string
	}{
		{[]string{"ctrl+a", "n"}, "n"},
		{[]string{"ctrl+a"}, "Ctrl+a u"},
	} {
		kb.WindowManagement["new_window"] = tc.keys
		m.KeybindRegistry.Reload(m.UserConfig)
		if got := m.welcomeShortcuts().pane; got != tc.want {
			t.Errorf("keys %v showed %q, want %q", tc.keys, got, tc.want)
		}
	}
}

func TestWelcomeUsesConfiguredShortcuts(t *testing.T) {
	m := newNarrowOS(t, 80, 24)
	m.IsDaemonSession = true
	m.DaemonClient = &session.TUIClient{}
	m.renderOverlays()
	kb := &m.UserConfig.Keybindings
	kb.WindowManagement["new_window"] = []string{"f5"}
	kb.WindowManagement["new_session"] = []string{"f7"}
	kb.ModeControl["toggle_help"] = []string{"f8"}
	kb.ModeControl["open_settings"] = []string{"f9"}
	m.KeybindRegistry.Reload(m.UserConfig)
	m.renderOverlays()
	box := ansi.Strip(m.welcome.box)
	for _, want := range []string{"F5  new window", "F7  new session", "F8  help", "F9  settings"} {
		if !strings.Contains(box, want) {
			t.Errorf("missing %q after reload:\n%s", want, box)
		}
	}
	m.Settings.Simple = true
	if got := ansi.Strip(m.welcomeBox(64, 20)); !strings.Contains(got, "F5  new terminal") {
		t.Errorf("Simple controls show a stale key:\n%s", got)
	}
	if got := ansi.Strip(m.welcomeBox(24, 5)); !strings.Contains(got, "F5") {
		t.Errorf("the compact hint lost the key:\n%s", got)
	}
}

func TestWelcomeShowsRemainingShortcuts(t *testing.T) {
	m := newNarrowOS(t, 80, 24)
	m.IsDaemonSession = true
	m.DaemonClient = &session.TUIClient{}
	kb := &m.UserConfig.Keybindings
	kb.WindowManagement["new_window"] = nil
	kb.WindowManagement["new_session"] = nil
	kb.ModeControl["toggle_help"] = nil
	kb.ModeControl["open_settings"] = nil
	m.KeybindRegistry.Reload(m.UserConfig)
	box := ansi.Strip(m.welcomeBox(64, 20))
	for _, want := range []string{"Ctrl+b c  new window", "Ctrl+b ?  help", "Ctrl+b ,  settings"} {
		if !strings.Contains(box, want) {
			t.Errorf("missing %q:\n%s", want, box)
		}
	}
	if strings.Contains(box, " N  new session") {
		t.Errorf("the removed session key is still visible:\n%s", box)
	}
}

func TestWelcomeRequiresDaemonForNewSession(t *testing.T) {
	m := newNarrowOS(t, 100, 26)
	m.IsDaemonSession = true
	m.DaemonClient = &session.TUIClient{}
	m.renderOverlays()
	if got := ansi.Strip(m.welcome.box); !strings.Contains(got, "new session") {
		t.Fatalf("a connected client can open a session:\n%s", got)
	}
	m.IsDaemonSession = false
	m.DaemonClient = nil
	m.renderOverlays()
	if got := ansi.Strip(m.welcome.box); strings.Contains(got, "new session") || !strings.Contains(got, "new window") {
		t.Errorf("standalone should offer a window only:\n%s", got)
	}
}
