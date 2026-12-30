package input

import (
	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func runContextMenuAction(action string, o *app.OS) (*app.OS, tea.Cmd) {
	if action == "" {
		return o, nil
	}
	if name, ok := config.MenuNameOf(action); ok {
		o.OpenSubmenu(name)
		o.ClearMenuTarget()
		return o, nil
	}
	if o.RunPaneMenuAction(action) {
		o.ClearMenuTarget()
		return o, nil
	}
	if cmd, ok := o.NavigatorRunMenu(action); ok {
		o.ClearMenuTarget()
		return o, cmd
	}
	dispatcher := GetDispatcher()
	if !dispatcher.HasAction(action) {
		o.ClearMenuTarget()
		return o, nil
	}
	next := o
	var cmd tea.Cmd
	if o.MenuTargetOnSecondary() {
		o.WithSecondarySidebar(func() {
			next, cmd = dispatcher.Dispatch(action, tea.KeyPressMsg{}, o)
		})
	} else {
		next, cmd = dispatcher.Dispatch(action, tea.KeyPressMsg{}, o)
	}
	next.ClearMenuTarget()
	return next, cmd
}

func handleContextMenuKey(msg tea.KeyPressMsg, o *app.OS) (*app.OS, tea.Cmd) {
	key := commandKey(msg)
	if listKey(o, key, true, listPage, o.ContextMenuMove) {
		return o, nil
	}
	switch key {
	case "esc", "left":
		o.ContextMenuBack(key == "esc")
	case "right":
		action := o.ContextMenuSelectedAction()
		if _, ok := config.MenuNameOf(action); ok {
			return runContextMenuAction(action, o)
		}
		o.ClearMenuTarget()
	case "ctrl+c":
		o.CloseContextMenu()
	case "shift+tab":
		o.ContextMenuMove(-1)
	case "tab":
		o.ContextMenuMove(1)
	case "enter", "space":
		action := o.ContextMenuSelectedAction()
		o.CloseContextMenu()
		return runContextMenuAction(action, o)
	default:
		if action := o.ContextMenuKeyAction(key); action != "" {
			o.CloseContextMenu()
			return runContextMenuAction(action, o)
		}
	}
	return o, nil
}
