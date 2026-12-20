package app

import (
	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/a11y"
)

type a11yBridge interface {
	Publish(a11y.Tree)
	Close()
}

type a11yReadyMsg struct {
	bridge a11yBridge
	reader bool
}

func (m *OS) startA11y() tea.Cmd {
	if m.IsSSHMode || m.RemoteClient || !a11yAvailable {
		return nil
	}
	want := m.Settings.ScreenReader
	return func() tea.Msg {
		reader := !want && a11yReaderOn()
		if !want && !reader {
			return nil
		}
		b, err := a11yStart()
		if err != nil {
			return nil
		}
		return a11yReadyMsg{bridge: b, reader: reader}
	}
}

func (m *OS) handleA11yReady(msg a11yReadyMsg) {
	if m.a11y != nil {
		msg.bridge.Close()
		return
	}
	m.a11y = msg.bridge
	if msg.reader {
		m.Settings.ScreenReader = true
	}
	m.MarkAllDirty()
}

func (m *OS) publishA11y() {
	if m.a11y != nil {
		m.a11y.Publish(m.a11yTree())
	}
}
