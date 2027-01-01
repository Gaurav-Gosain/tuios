package app

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/tour"
)

func tourButtonName(s tour.Step) string {
	switch s.Wait {
	case "row", "rail", "width", "context", "side", "machine", "picture", "markdown", "code", "look", "picked", "":
		return ""
	case "pane":
		if strings.Contains(s.Text, "{new_window}") {
			return "Open"
		}
		return "Split"
	case "trip":
		return "Switch"
	case "two":
		return "Split"
	case "hidden", "toggle", "scratch", "zoom":
		return "Toggle"
	case "menu", "palette", "copy", "sessions", "files", "layout", "theme", "settings", "agents", "keys", "help", "copies", "board":
		return "Open"
	case "master-stack", "scrolling", "bsp":
		return "Apply"
	case "line", "block":
		return "Select"
	case "move":
		if strings.Contains(s.Text, "{swap_left}") {
			return "Swap"
		}
	}
	return strings.ToUpper(s.Wait[:1]) + s.Wait[1:]
}

func (m *OS) tourClick() tea.Cmd {
	t := &m.tour
	s := t.steps[t.at]
	_, text, _ := strings.Cut(s.Text, "{")
	action, _, _ := strings.Cut(text, "}")
	switch s.Wait {
	case "menu":
		m.ArmLeader()
		return nil
	case "focus":
		action = m.tourOtherPane()
	case "trip":
		ws := t.mark.workspace
		if m.CurrentWorkspace == ws {
			ws = m.tourOtherWorkspace()
		}
		m.switchToWorkspace(ws, -1)
		return nil
	case "two":
		return m.FilesTwoSides()
	case "hidden":
		m.FilesToggleHidden()
		return nil
	case "board":
		return m.CockpitToggleBoard()
	case "tile":
		if t.pin != "" && t.pin == m.PiPWindowID() && m.GetFocusedWindowID() != t.pin {
			m.JumpToPiP()
		}
	case "pin":
		if m.PiPWindowID() != "" {
			return nil
		}
		m.TogglePiP()
		return nil
	case "master-stack":
		action = "layout_master_stack"
	case "scrolling", "layout":
		action = "layout_scrolling"
	case "bsp":
		action = "layout_bsp"
	case "help":
		action = "toggle_help"
	case "theme":
		action = "theme_picker"
	case "settings":
		if action == "command_palette" {
			m.OpenSettings()
			m.SettingsSearchStart("gap")
			return nil
		}
	case "line", "block", "clear", "search", "select":
		w := m.GetFocusedWindow()
		handle := getInputHandler()
		if !w.InCopyMode() || m.KeybindRegistry == nil || handle == nil {
			return nil
		}
		key := "enter"
		if w.CopyMode.State != terminal.CopyModeSearch {
			if s.Wait == "select" && w.CopyMode.State.InVisual() {
				action = config.ActionCopyModeYank
			}
			keys := m.KeybindRegistry.Keys(config.TableCopyMode, action)
			if len(keys) == 0 {
				return nil
			}
			key = keys[0]
		}
		_, cmd := handle(m.parseKeyToMessage(key), m)
		return cmd
	}
	cmd, _ := m.runPaletteAction(action)
	return cmd
}
