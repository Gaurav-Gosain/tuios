package app

import (
	"slices"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

const tmlFocusSettle = 400 * time.Millisecond

const tmlRanWindow = 2 * time.Second

func (m *OS) focusOpenedSurfaces(created []*terminal.Window) bool {
	for _, w := range slices.Backward(created) {
		if w == nil || w.Kind != session.WindowKindTML || w.Minimized || w.Workspace != m.CurrentWorkspace || !m.DrawsTML(w) {
			continue
		}
		if m.ShowInbox || m.AnyOverlayOpen() || m.SidebarFocused {
			return false
		}
		v := m.tmlViewOf(w)
		person := v != nil && v.byPerson
		moved := false
		if m.GetFocusedWindow() != w {
			now := time.Now()
			if !person && !m.tml.typedAt.IsZero() && now.Sub(m.tml.typedAt) < inboxPopQuiet {
				return false
			}
			i := m.WindowIndex(w)
			if i < 0 {
				return false
			}
			m.FocusWindow(i)
			if !person {
				m.tml.settleWin, m.tml.settleUntil = w.ID, now.Add(tmlFocusSettle)
			}
			moved = true
		}
		if m.Mode != TerminalMode {
			m.ChooseMode(TerminalMode, ModeCauseAction)
		}
		return moved
	}
	return false
}

// NoteTyping records a key the person typed into a pane. An enter clears
// it: the line it ran most likely opened the surface. See
// focusOpenedSurfaces.
func (m *OS) NoteTyping(key string) {
	if key == "enter" {
		m.tml.typedAt = time.Time{}
		m.tml.enterWin, m.tml.enterAt = "", time.Time{}
		if w := m.GetFocusedWindow(); w != nil {
			m.tml.enterWin, m.tml.enterAt = w.ID, time.Now()
		}
		return
	}
	m.tml.typedAt = time.Now()
}

// TMLHovered is the TML window the pointer was last over, or nil.
func (m *OS) TMLHovered() *terminal.Window {
	if m.tml.hoverWin == "" {
		return nil
	}
	return m.windowByID(m.tml.hoverWin)
}

// SetTMLHovered records the TML window the pointer is over, nil for none.
func (m *OS) SetTMLHovered(w *terminal.Window) {
	m.tml.hoverWin = ""
	if w != nil {
		m.tml.hoverWin = w.ID
	}
}

func (m *OS) tmlSettling(w *terminal.Window) bool {
	if w == nil || w.ID != m.tml.settleWin || !time.Now().Before(m.tml.settleUntil) {
		return false
	}
	m.ShowNotification("A surface just opened. Read it, then press the key again", "warning", m.Settings.NotificationDuration)
	return true
}

func (m *OS) tmlRanByPerson(caller string) bool {
	return caller != "" && caller == m.tml.enterWin && time.Since(m.tml.enterAt) < tmlRanWindow
}
