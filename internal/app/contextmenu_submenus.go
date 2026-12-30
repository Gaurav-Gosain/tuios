package app

import (
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/invisible"
)

const (
	moveToNew        = "move_to_new_workspace"
	menuAccentPrefix = "pane_accent:"
)

func (m *OS) moveMenuItems() []ContextMenuItem {
	var items []ContextMenuItem
	for _, ws := range m.occupiedWorkspaces() {
		label := strconv.Itoa(m.workspaceDisplayNumber(ws))
		if name := invisible.Strip(printableTitle(m.workspaceGivenName(ws))); name != "" {
			label += "  " + name
		}
		count := countOf(m.GetWorkspaceWindowCount(ws), "pane")
		if ws == m.CurrentWorkspace {
			count = "Here · " + count
			if m.Settings.UseASCIIOnly {
				count = strings.Replace(count, "·", "-", 1)
			}
		}
		items = append(items, ContextMenuItem{Label: label, detail: count, Action: "send_to_workspace_" + strconv.Itoa(ws), Dim: ws == m.CurrentWorkspace})
	}
	if len(items) > 0 {
		items = append(items, separator())
	}
	return append(items, ContextMenuItem{Icon: glyphNew, Label: "New workspace", Action: moveToNew, Dim: m.NewWorkspaceTarget() == 0})
}

func (m *OS) accentMenuItems(picker ContextMenuItem) []ContextMenuItem {
	var items []ContextMenuItem
	for i := accentBrightCount; i < accentSwatchCount; i++ {
		name := accentSlotNames[i]
		items = append(items, ContextMenuItem{Icon: glyphSwatch, Label: strings.ToUpper(name[:1]) + name[1:], Action: menuAccentPrefix + strconv.Itoa(i), swatch: i})
	}
	picker.Label = "More colors..."
	return append(items, separator(), picker, ContextMenuItem{Icon: glyphClear, Label: "Clear accent", Action: menuAccentPrefix + "clear"})
}

// RunPaneMenuAction handles the pane choices that have no equivalent key binding.
func (m *OS) RunPaneMenuAction(action string) bool {
	if m.menuFrom == nil || m.menuFrom.Target != CtxTargetPane {
		return false
	}
	if action == moveToNew {
		if ws := m.NewWorkspaceTarget(); ws != 0 {
			m.MoveWindowToWorkspace(m.FocusedWindow, ws)
		}
		return true
	}
	value, ok := strings.CutPrefix(action, menuAccentPrefix)
	if !ok {
		return false
	}
	if w := m.GetFocusedWindow(); w != nil {
		if value == "clear" {
			m.ClearWindowAccent(w.ID)
		} else if slot, err := strconv.Atoi(value); err == nil && slot >= 0 && slot < accentSwatchCount {
			m.SetWindowAccent(w.ID, SlotAccent(slot))
		}
	}
	return true
}
