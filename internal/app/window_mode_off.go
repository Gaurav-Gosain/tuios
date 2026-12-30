package app

import (
	"fmt"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

// WindowModeOff reports whether keybindings.window_mode is false.
func (m *OS) WindowModeOff() bool { return m.Settings.NoWindowMode }

func (m *OS) windowModeRefused() bool {
	return m.Settings.NoWindowMode && m.GetFocusedWindow() != nil
}

func (m *OS) settleWindowModeOff() {
	if !m.Settings.NoWindowMode || m.Mode != WindowManagementMode || m.modeBorrowed() {
		return
	}
	if m.GetFocusedWindow() == nil {
		return
	}
	m.ChooseMode(TerminalMode, ModeCauseAction)
}

// NoteWindowModeOff is what a key that only enters window mode does while
// window mode is off. The first such key in a client shows a notice that
// says so and names the leader. The keys after it do nothing.
func (m *OS) NoteWindowModeOff() {
	if m.windowModeNoted {
		return
	}
	m.windowModeNoted = true
	m.ShowNotification("Window mode is off. Press "+config.KeyLabel(m.Settings.LeaderKey)+" for window actions.",
		"info", m.Settings.NotificationDuration)
}

func (m *OS) clearPaneHint() {
	if m.paneHint != "" {
		m.ClearNotification(m.paneHint)
		m.paneHint = ""
	}
}

func (m *OS) firstTypeKey() string {
	if m.paneEntered || m.LearnMode || m.WindowModeOff() {
		return ""
	}
	return config.KeyLabel(m.pressFor("enter_terminal_mode", ""))
}

func (m *OS) typingHint() string {
	if m.Mode != WindowManagementMode || m.GetFocusedWindow() == nil {
		return ""
	}
	key := m.firstTypeKey()
	if key == "" {
		return ""
	}
	return "Press " + key + " to type in the pane."
}

func (m *OS) noteWindowCreated(count int) {
	text := fmt.Sprintf("Window created (%d total)", count)
	if hint := m.typingHint(); hint != "" {
		m.clearPaneHint()
		if m.GetRenderWidth() <= 90 {
			text = fmt.Sprintf("%s  (%d)", hint, count)
		} else {
			text = hint + "  " + text
		}
		m.paneHint = text
	}
	m.showAmbientNotification(text, "info", 2*time.Second)
}

// NoteUnusedLetter shows the typing key until the first entry into a pane.
func (m *OS) NoteUnusedLetter() {
	if hint := m.typingHint(); hint != "" {
		m.clearPaneHint()
		m.paneHint = hint
		m.ShowNotification(hint, "info", m.Settings.NotificationDuration)
	}
}
