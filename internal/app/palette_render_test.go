package app

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

func TestViewsPreserveSharedPalette(t *testing.T) {
	withTheme(t, theme.NoneID)
	truecolorForTest(t)

	check := func(name string, draw func(*OS)) {
		t.Run(name, func(t *testing.T) {
			m := newNarrowOS(t, 120, 40)
			m.Settings.PaneOverlays = false
			pal := theme.UIPtr()
			before := *pal
			draw(m)
			if *pal != before {
				t.Errorf("Drawing the view changed the shared palette (-before +after)\n%s", cmp.Diff(before, *pal))
			}
		})
	}

	check("welcome", func(m *OS) {
		m.welcomeAsk = true
		m.welcomeBox(120, 40)
	})
	check("dock", func(m *OS) { m.renderDock() })
	check("sidebar", func(m *OS) {
		m.Settings.SidebarEnabled = true
		m.renderSidebar()
	})
	check("help", func(m *OS) { m.renderHelpPanel() })
	check("command palette", func(m *OS) { m.renderCommandPalette() })
	check("accent picker", func(m *OS) { m.renderAccentPicker() })
	check("theme picker", func(m *OS) { m.renderLivePicker(m.themePickerPanel()) })
	check("layout picker", func(m *OS) { m.renderLayoutPicker() })
	check("host picker", func(m *OS) { m.renderHostPicker() })
	check("dock editor", func(m *OS) { m.renderDockEditor() })
	check("sidebar editor", func(m *OS) { m.renderSectionEditor() })
	check("settings", func(m *OS) { m.renderSettings() })
	check("keybindings", func(m *OS) { m.renderKeybindManager() })
	check("navigator", func(m *OS) { m.renderNavigator() })
	check("launcher", func(m *OS) { m.renderLauncher() })
	check("transfers", func(m *OS) { m.renderTransfers() })
	check("agent mail", func(m *OS) { m.renderAgentMail() })
	check("files", func(m *OS) { m.renderFilesView() })
	check("quick look", func(m *OS) { m.renderQuickLook() })
	check("cockpit", func(m *OS) { m.renderCockpit() })
	check("review", func(m *OS) {
		m.Settings.PaneBackground = "#203040"
		m.review.open = true
		m.renderReview()
	})
	check("release notes", func(m *OS) {
		m.relNotes = releaseNotesState{open: true, text: "Notes"}
		m.renderReleaseNotes(nil)
	})
	check("quit dialog", func(m *OS) {
		m.OpenQuitMenu()
		m.noteDialog()
		m.renderQuitMenu()
	})
}

func TestEmptyThemeSearchShowsRecovery(t *testing.T) {
	m := newNarrowOS(t, 120, 40)
	m.OpenThemePicker()
	m.themeList.Query.Set("zzqqzz")
	panel, _, _ := m.renderLivePicker(m.themePickerPanel())
	text := kitPlain(m, "themepicker", panel)
	if !strings.Contains(text, "clear the search") || strings.Contains(text, "apply") {
		t.Errorf("empty search should offer to clear the filter: %s", text)
	}
	m.themeList.Query.Set("")
	if m.livePickerOverlay(m.themePickerPanel()).Count == 0 {
		t.Fatal("clearing the filter did not restore the themes")
	}
}
