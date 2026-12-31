//go:build !js

package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestMachineSheetKeepsAllAddressFields(t *testing.T) {
	for _, size := range [][2]int{{60, 20}, {80, 24}, {120, 40}, {200, 60}} {
		m := newNarrowOS(t, size[0], size[1])
		m.OpenMachineSheet("")
		m.MachineSheetType("buildbox")
		m.MachineSheetKey(tea.KeyPressMsg{Code: tea.KeyTab})
		m.MachineSheetKey(tea.KeyPressMsg{Code: tea.KeyTab})
		m.MachineSheetType("laptop")
		out, _ := m.renderMachineSheet()
		plain := ansi.Strip(out)
		for _, want := range []string{"Pick", "Test", "Set up", "Both ways", "Done", "Address", "Name", "This machine's address", "laptop", "Test buildbox"} {
			if !strings.Contains(plain, want) {
				t.Fatalf("%v: missing %q\n%s", size, want, plain)
			}
		}
	}
}

func TestNarrowPanelHintsFit(t *testing.T) {
	m := newNarrowOS(t, 60, 20)
	out, _ := m.RenderHelpMenu()
	if plain := kitPlain(m, "help", out); !strings.Contains(plain, "A workspace is a tmux window.") {
		t.Fatal(plain)
	}
	if plain := kitPlain(m, "help", out); !strings.Contains(plain, "Toggle picture in picture") {
		t.Fatal(plain)
	}
	pal := m.overlayUI()
	if s := ansi.Strip(m.navigatorSearchLine(50, pal.Surface, pal)); !strings.Contains(s, "Press / to search panes") {
		t.Fatal(s)
	}
	if ansi.StringWidth(commandLineHint) > 45 {
		t.Fatal(commandLineHint)
	}
	m.SessionName = "studio"
	m.OpenTaskCapture()
	out, _ = m.renderTaskCapture()
	if plain := ansi.Strip(out); !strings.Contains(plain, "Line 1 sets the title") || !strings.Contains(plain, "keep and close") {
		t.Fatal(plain)
	}
	for _, c := range ruleCases() {
		if c.name == "upgrade" || c.name == "unlock" {
			d := openRule(t, c, func(d *dialogKeysOS) { d.Width, d.Height = 60, 20 })
			if plain := ansi.Strip(d.screen()); !strings.Contains(plain, "Enter chooses.") {
				t.Fatal(plain)
			}
		}
	}
}
