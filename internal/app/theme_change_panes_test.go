package app

import (
	"image/color"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

// TestThemeChangeRepaintsPanes checks that each way to change the theme at
// runtime reaches the ANSI palette inside the panes, not only the chrome.
// set-config appearance.theme once changed the borders and left every pane on
// the old palette.
func TestThemeChangeRepaintsPanes(t *testing.T) {
	paths := []struct {
		name string
		set  func(m *OS, name string) error
	}{
		{"set-config appearance.theme", func(m *OS, name string) error { return m.SetConfig("appearance.theme", name) }},
		{"set-config theme", func(m *OS, name string) error { return m.SetConfig("theme", name) }},
		{"tape SetTheme", func(m *OS, name string) error { return m.SetTheme(name) }},
		{"settings page", func(m *OS, name string) error { m.applyTheme(name); return nil }},
	}
	for _, p := range paths {
		t.Run(p.name, func(t *testing.T) {
			t.Cleanup(func() { _ = theme.Initialize("") })
			m := &OS{Settings: config.Global, UserConfig: config.DefaultConfig()}
			m.UserConfig.Appearance.Theme = "nord"
			config.ApplyAppearanceConfig(m.UserConfig, &m.Settings)
			w := newTestWindow(t, "theme-change", 40, 10)
			w.UpdateThemeColors()
			m.Windows = []*terminal.Window{w}
			nord := paneRed(t, w)

			if err := p.set(m, "dracula"); err != nil {
				t.Fatal(err)
			}
			_, _, _, pal, ok := theme.EmulatorColors()
			if !ok {
				t.Fatal("dracula gives no emulator colours")
			}
			if sameColor(pal[1], nord) {
				t.Fatal("nord and dracula have the same red: the test proves nothing")
			}
			if got := paneRed(t, w); !sameColor(got, pal[1]) {
				t.Errorf("pane red is %v after the change, want dracula's %v", got, pal[1])
			}
		})
	}
}

func paneRed(t *testing.T, w *terminal.Window) color.Color {
	t.Helper()
	w.LockIO()
	defer w.UnlockIO()
	return w.Terminal.PaletteColor(1)
}
