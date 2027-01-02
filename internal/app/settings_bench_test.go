package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

func benchSettingsOS(b *testing.B) *OS {
	b.Helper()
	cfg := config.DefaultConfig()
	m := &OS{
		Width:            160,
		Height:           45,
		Settings:         config.Global,
		UserConfig:       cfg,
		KeybindRegistry:  config.NewKeybindRegistry(cfg),
		ShowSettings:     true,
		CurrentWorkspace: 1,
		NumWorkspaces:    9,
	}
	return m
}

func BenchmarkSettings(b *testing.B) {
	b.Run("categories", func(b *testing.B) {
		m := benchSettingsOS(b)
		_ = m.settingsCategories()
		b.ReportAllocs()
		for b.Loop() {
			_ = m.settingsCategories()
		}
	})
	b.Run("move-and-render", func(b *testing.B) {
		m := benchSettingsOS(b)
		_, _, _ = m.renderSettings()
		b.ReportAllocs()
		for b.Loop() {
			m.SettingsMove(1)
			_, _, _ = m.renderSettings()
		}
	})
	b.Run("search-render", func(b *testing.B) {
		m := benchSettingsOS(b)
		m.settingsSearch.open = true
		m.settingsSearch.query.Set("dim")
		m.settingsSearch.hits = m.searchSettings(m.settingsCategories(), "dim")
		_, _, _ = m.renderSettings()
		b.ReportAllocs()
		for b.Loop() {
			m.settingsSearch.hits = m.searchSettings(m.settingsCategories(), "dim")
			_, _, _ = m.renderSettings()
		}
	})
}

func TestThemeSettingPopulatesOptions(t *testing.T) {
	cfg := config.DefaultConfig()
	m := &OS{
		Width:            160,
		Height:           45,
		Settings:         config.Global,
		UserConfig:       cfg,
		KeybindRegistry:  config.NewKeybindRegistry(cfg),
		ShowSettings:     true,
		CurrentWorkspace: 1,
		NumWorkspaces:    9,
	}
	want := 1 + len(theme.AvailableThemes())
	item := m.themeItem()
	if len(item.Options) != want || item.Options[0] != themeNone {
		t.Fatalf("Theme options len=%d (first=%q), want %d (first=%q)",
			len(item.Options), firstOrEmpty(item.Options), want, themeNone)
	}
}

func firstOrEmpty(s []string) string {
	if len(s) == 0 {
		return ""
	}
	return s[0]
}
