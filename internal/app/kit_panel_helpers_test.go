package app

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func kitPlain(m *OS, id, content string) string {
	if s := m.kit.of(id, content); s != nil {
		return s.frame.Buf.String()
	}
	return ansi.Strip(content)
}

func TestEmptyPickersShowOnlyAvailableActions(t *testing.T) {
	for _, size := range [][2]int{{60, 20}, {80, 24}, {120, 40}, {200, 60}} {
		m := newNarrowOS(t, size[0], size[1])
		check := func(id, content, want, absent string) {
			t.Helper()
			plain := kitPlain(m, id, content)
			if !strings.Contains(plain, want) || strings.Contains(plain, absent) {
				t.Fatalf("%v: %s\n%s", size, id, plain)
			}
		}
		m.paletteList.Query.Set("zzzunmatched")
		_, _, hints := m.paletteLayout(nil)
		if len(hints) != 2 || hints[0].Key != "ctrl+u" || hints[1].Key != "esc" {
			t.Fatalf("%v: palette hints %v", size, hints)
		}
		out, _, _ := m.renderLayoutPicker()
		check("layout", out, "Save layout", "delete")
		m.layoutList.Query.Set("other")
		out, _, _ = m.renderLayoutPicker()
		check("layout", out, "clear the search", "apply")
		m.layoutList.Reset()
		m.LayoutPickerItems = []LayoutTemplate{{Name: "studio"}}
		out, _, _ = m.renderLayoutPicker()
		check("layout", out, "delete", "No saved layouts")
		out, _, _ = m.renderBufferChooser()
		check(overlayKindBuffers, out, "No paste buffers", "delete")
		out, _, _ = m.renderSlowCommands()
		check(overlayKindSlowCmds, out, "No slow commands", "go to pane")
		out, _, _ = m.renderPortsPicker()
		check(overlayKindPorts, out, "No forwards", "stop")
		m.ports.list.Query.Set("build:5173")
		out, _, _ = m.renderPortsPicker()
		check(overlayKindPorts, out, "add", "stop")
		out, _, _ = m.renderTransfers()
		check(overlayKindTransfers, out, "No copies", "clear ended")
		check("tape-manager", m.RenderTapeManager(), "Press r", "play")
		if !m.HandleTapeManagerInput("r") || m.TapeManager.Mode != TapeManagerNaming {
			t.Fatal("r did not start a new tape")
		}
	}
}

func TestEmptySearchAndKeyRecorderHints(t *testing.T) {
	for _, size := range [][2]int{{60, 20}, {80, 24}, {120, 40}, {200, 60}} {
		m := newNarrowOS(t, size[0], size[1])
		m.SettingsSearchStart("")
		for _, q := range []string{"", "zzzunmatched"} {
			m.SettingsSearchSetQuery(q)
			cfg := m.settingsOverlay(m.settingsCategories(), nil)
			if cfg.Count != 0 || len(cfg.Hints) != 1 || cfg.Hints[0].Key != "esc" {
				t.Fatalf("empty settings search %q: %v", q, cfg.Hints)
			}
		}
		m.SettingsSearchSetQuery("theme")
		if cfg := m.settingsOverlay(m.settingsCategories(), nil); cfg.Count == 0 || len(cfg.Hints) == 1 {
			t.Fatal("settings search lost the keys for a match")
		}
		m.SettingsSearchClose()
		m.OpenKeybindManager()
		m.KeybindSetTab(KeybindTabRecord)
		out, _, _ := m.renderKeybindManager()
		plain := kitPlain(m, "keybinds", out)
		if !strings.Contains(plain, "Bindings tab.") || !strings.Contains(plain, "Then press ctrl+r.") || strings.Contains(plain, "unbind") || strings.Contains(plain, "move") {
			t.Fatalf("%v: %s", size, plain)
		}
	}
}

func TestEmptyKeybindTabsHideRowActions(t *testing.T) {
	m := newNarrowOS(t, 80, 24)
	m.OpenKeybindManager()
	m.keybinds.report.Collisions = nil
	m.keybinds.report.GuestClashes = nil
	m.KeybindSetQuery("zzzunmatched")
	for _, tab := range []int{KeybindTabBindings, KeybindTabConflicts, KeybindTabGuests} {
		m.KeybindSetTab(tab)
		cfg := m.keybindOverlay()
		if cfg.Count != 0 {
			t.Fatalf("tab %d has %d rows", tab, cfg.Count)
		}
		for _, hint := range cfg.Hints {
			if hint.Key == "ctrl+d" || hint.Key == hintListMove || cfg.Search && hint.Key == "/" {
				t.Errorf("tab %d shows %v", tab, hint)
			}
		}
	}
}
