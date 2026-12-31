package app

import (
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

// SendsDaemonAction reports whether the key for action goes to the daemon
// as an intent instead of to its handler here.
func (m *OS) SendsDaemonAction(action string) bool {
	if !m.IsDaemonSession || !m.DaemonClient.DaemonActions() {
		return false
	}
	if m.previewPanes() && (session.IsDirectionAction(action) || session.IsLayoutAction(action) || session.IsDaemonAction(action)) {
		return false
	}
	if session.IsDirectionAction(action) {
		return !strings.HasPrefix(action, "focus_") && !strings.HasPrefix(action, "terminal_focus_") &&
			m.AutoTiling && m.LayoutModeName() == LayoutModeBSP && !m.SidebarFocused &&
			m.ResizesWithTiling(m.GetFocusedWindow())
	}
	if session.IsLayoutAction(action) {
		switch action {
		case "resize_master_grow", "resize_master_shrink", "resize_height_grow", "resize_height_shrink":
			return false
		case "rotate_split", "equalize_splits":
			return m.LayoutModeName() == LayoutModeBSP
		case "scroll_focus_left", "scroll_focus_right":
			return false
		case "layout_bsp", "layout_master_stack", "layout_scrolling", "layout_off":
			return false
		}
		if session.IsPaneSizeAction(action) {
			return m.AutoTiling && m.LayoutModeName() == LayoutModeBSP && !m.SidebarFocused &&
				m.ResizesWithTiling(m.GetFocusedWindow())
		}
		if session.IsTilingSchemeAction(action) {
			return m.AutoTiling && m.LayoutModeName() == LayoutModeBSP
		}
		if strings.HasPrefix(action, "scroll_") {
			return m.AutoTiling && m.UseScrollingLayout && !m.SidebarFocused && m.scrollOpsOn()
		}
		return action != "toggle_tiling" && action != "cycle_layout"
	}
	switch {
	case action == "mark_pane":
		return true
	case strings.HasPrefix(action, "join_marked_"):
		return m.AutoTiling && m.UseBSPLayout && !m.UseScrollingLayout
	}
	if !session.IsDaemonAction(action) {
		return false
	}
	switch action {
	case "move_workspace_left", "move_workspace_right", "close_workspace":
		return false
	}
	return true
}

// SendDaemonAction sends the key for action to the daemon. A focus it moves
// arrives with the push, and enters terminal mode there when the person
// asked for that on a targeted focus (auto_enter_terminal_on_focus).
func (m *OS) SendDaemonAction(action string) {
	if strings.HasPrefix(action, "select_window_") && m.Settings.AutoEnterTerminalOnFocus != config.AutoEnterTerminalOff {
		m.focusEnterPending = true
	}
	m.intentSent = true
	if err := m.DaemonClient.SendIntent("Action", action); err != nil {
		m.focusEnterPending = false
		m.ShowNotification("Could not reach the daemon: "+err.Error(), "error", m.Settings.NotificationDuration)
		return
	}
	m.announceLayoutAction(action)
	if action == "mark_pane" {
		m.announceMark()
	}
}

func (m *OS) announceMark() {
	w := m.GetFocusedWindow()
	if w == nil {
		return
	}
	if m.MarkedPaneID == w.ID {
		m.ShowNotification("Mark cleared", "info", m.Settings.NotificationDuration)
		return
	}
	m.ShowNotification("Pane marked: "+w.Title(), "info", m.Settings.NotificationDuration)
}

func (m *OS) announceLayoutAction(action string) {
	d := m.Settings.NotificationDuration
	ws := m.CurrentWorkspace
	if !m.AutoTiling {
		return
	}
	switch action {
	case "rotate_split":
		m.ShowNotification("Split rotated", "info", d)
	case "equalize_splits":
		m.ShowNotification("Splits equalized", "info", d)
	case "cycle_master_position":
		pos := m.masterLayoutFor(ws).Position
		i := slices.Index(config.MasterPositions, pos)
		m.ShowNotification(MasterPositionMessage(m, config.MasterPositions[(i+1)%len(config.MasterPositions)]), "info", d)
	case "add_master":
		n := m.masterLayoutFor(ws).Count
		if n < len(m.tilablePanes(ws)) {
			n++
		}
		m.ShowNotification(MasterCountMessage(m, config.ClampMasterCount(n)), "info", d)
	case "remove_master":
		m.ShowNotification(MasterCountMessage(m, config.ClampMasterCount(m.masterLayoutFor(ws).Count-1)), "info", d)
	case "cycle_tiling_scheme":
		if t := m.WorkspaceTrees[ws]; t != nil {
			m.ShowNotification("Tiling scheme: "+TilingSchemeLabel(t.AutoScheme.Next().String()), "info", d)
		}
	default:
		if scheme, ok := strings.CutPrefix(action, "set_tiling_scheme_"); ok {
			m.ShowNotification("Tiling scheme: "+TilingSchemeLabel(scheme), "info", d)
		}
		if pos, ok := strings.CutPrefix(action, "set_master_position_"); ok && config.IsMasterPosition(pos) {
			m.ShowNotification(MasterPositionMessage(m, pos), "info", d)
		}
	}
}

func (m *OS) takeFocusEnter(focusChanged bool) {
	if !m.focusEnterPending || !focusChanged {
		return
	}
	m.focusEnterPending = false
	if m.Mode == WindowManagementMode && m.FocusedWindow >= 0 {
		m.ChooseMode(TerminalMode, ModeCauseKey)
	}
}

// TakeIntentSent reports whether the input just handled sent a daemon action
// and clears the mark. The push that follows every input must not go out
// then: it carries this client's state from before the action, and landing
// after the daemon ran it, it put the panes' rectangles back where they were
// before, so the next sync moved them there (a swap undone on screen at the
// next close).
func (m *OS) TakeIntentSent() bool {
	sent := m.intentSent
	m.intentSent = false
	return sent
}
