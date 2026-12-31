//go:build js

package app

import (
	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

const overlayKindHelpAnswer = "helpanswer"

type helpAnswer struct{ open bool }

type helpRowsMemo struct{}

func (m *OS) paletteHelpRows(string) []CommandPaletteItem { return nil }

// OpenHelpSearch says the browser build cannot search the help.
func (m *OS) OpenHelpSearch() tea.Cmd {
	m.ShowNotification("This session cannot search the help. Run 'tuios help TOPIC' in a terminal.", "info", m.Settings.NotificationDuration)
	return nil
}

// HelpAnswerOpen is always false in the browser build.
func (m *OS) HelpAnswerOpen() bool { return false }

// CloseHelpAnswer does nothing in the browser build.
func (m *OS) CloseHelpAnswer() {}

// HelpAnswerScroll does nothing in the browser build.
func (m *OS) HelpAnswerScroll(int) {}

// HelpAnswerKey does nothing in the browser build.
func (m *OS) HelpAnswerKey(string) tea.Cmd { return nil }

func (m *OS) renderHelpAnswer() (string, overlay.Geometry, []overlayRowHit) {
	return "", overlay.Geometry{}, nil
}

func helpEmpty(string) string {
	return "This session cannot search the help. Run 'tuios help TOPIC' in a terminal."
}
