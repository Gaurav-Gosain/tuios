package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestPaneTypingHintUntilFirstEntry(t *testing.T) {
	withSidebar(t, false, "right", 24)
	newClient := func() *OS {
		m := newNarrowOS(t, 100, 30)
		closeWindowsAtEnd(t, m)
		m.Client = ClientLocal
		m.KeybindRegistry = config.NewKeybindRegistry(config.DefaultConfig())
		m.Mode = WindowManagementMode
		return m
	}
	create := func(m *OS) string {
		src := keystrokeOS(t, 1, 100, 30)
		_, _ = m.update(StateSyncMsg{State: src.BuildSessionState()})
		return lastNote(m)
	}
	m := newClient()
	if got := create(m); !strings.Contains(got, "Press i to type in the pane.") || !strings.Contains(got, "1") || m.Mode != WindowManagementMode {
		t.Fatalf("creation notice %q, mode %v", got, m.Mode)
	}
	m.ChooseMode(TerminalMode, ModeCauseClick)
	if strings.Contains(lastNote(m), "type in the pane") {
		t.Fatal("hint survived a click")
	}
	if got := create(newClient()); got != "Window created (1 total)" {
		t.Fatalf("next launch: %q", got)
	}
}
