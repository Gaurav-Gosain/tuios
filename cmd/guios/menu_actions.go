package main

import (
	"runtime"
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

type menuAction struct {
	id     string
	menu   string
	global bool
}

var menuActions = []menuAction{
	{id: "gui_split_root_right", menu: "Pane"},
	{id: "gui_split_root_down", menu: "Pane"},
	{id: "gui_reopen_closed", menu: "Pane"},
	{id: "gui_switcher", menu: "Pane"},
	{id: "gui_switcher_back", menu: "Pane"},
	{id: "gui_pane_picker", menu: "Pane"},
	{id: "toggle_multifocus_active", menu: "Pane"},
	{id: "swap_left", menu: "Pane"},
	{id: "swap_right", menu: "Pane"},
	{id: "swap_up", menu: "Pane"},
	{id: "swap_down", menu: "Pane"},
	{id: "gui_resize_left", menu: "Pane"},
	{id: "gui_resize_right", menu: "Pane"},
	{id: "gui_resize_up", menu: "Pane"},
	{id: "gui_resize_down", menu: "Pane"},
	{id: "send_to_workspace_1", menu: "Workspace"},
	{id: "send_to_workspace_2", menu: "Workspace"},
	{id: "send_to_workspace_3", menu: "Workspace"},
	{id: "send_to_workspace_4", menu: "Workspace"},
	{id: "send_to_workspace_5", menu: "Workspace"},
	{id: "send_to_workspace_6", menu: "Workspace"},
	{id: "send_to_workspace_7", menu: "Workspace"},
	{id: "send_to_workspace_8", menu: "Workspace"},
	{id: "send_to_workspace_9", menu: "Workspace"},

	{id: "gui_copy_mode", menu: "Edit"},
	{id: "gui_keys", menu: "View"},
	{id: "settings.open", menu: "Kero"},
	{id: "cli.install", menu: "Kero"},
	{id: "app.quitAll", menu: "Kero"},
	{id: "session.new", menu: "Session"},
	{id: "session.newHome", menu: "Session"},
	{id: "session.newWorktree", menu: "Session"},
	{id: "project.open", menu: "Session"},
	{id: "host.add", menu: "Session"},
	{id: "palette.open", menu: "Session"},
	{id: "conversation.resume", menu: "Session"},
	{id: "session.attention", menu: "Session"},
	{id: "agents.toggle", menu: "Session"},
	{id: "agents.new", menu: "Session"},
	{id: "machine.keepAwake", menu: "Session"},
	{id: "machine.forwards", menu: "Session"},
	{id: "reply.mention", menu: "Session"},
	{id: "reply.preview", menu: "Session"},
	{id: "agents.artifacts", menu: "Session"},
	{id: "popup.close", menu: "Session"},
	{id: "learn.tour", menu: "View"},
	{id: "learn.tutor", menu: "View"},
	{id: "session.next", menu: "Session"},
	{id: "session.previous", menu: "Session"},
	{id: "session.rename", menu: "Session"},
	{id: "session.color", menu: "Session"},
	{id: "session.space", menu: "Session"},
	{id: "space.rename", menu: "Session"},
	{id: "pane.restart", menu: "Session"},
	{id: "pane.close", menu: "Session"},
	{id: "session.close", menu: "Session"},
	{id: "find.open", menu: "Edit"},
	{id: "find.next", menu: "Edit"},
	{id: "find.previous", menu: "Edit"},
	{id: "pane.new", menu: "Pane"},
	{id: "pane.split.right", menu: "Pane"},
	{id: "pane.split.down", menu: "Pane"},
	{id: "pane.browser", menu: "Pane"},
	{id: "browser.address", menu: "Pane"},
	{id: "pane.zoom", menu: "Pane"},
	{id: "pane.stack.with", menu: "Pane"},
	{id: "pane.stack.next", menu: "Pane"},
	{id: "pane.stack.previous", menu: "Pane"},
	{id: "pane.unstack", menu: "Pane"},
	{id: "pane.next", menu: "Pane"},
	{id: "pane.previous", menu: "Pane"},
	{id: "pane.left", menu: "Pane"},
	{id: "pane.right", menu: "Pane"},
	{id: "pane.up", menu: "Pane"},
	{id: "pane.down", menu: "Pane"},
	{id: "layout.bsp", menu: "Layout"},
	{id: "layout.master", menu: "Layout"},
	{id: "layout.scrolling", menu: "Layout"},
	{id: "layout.floating", menu: "Layout"},
	{id: "layout.next", menu: "Layout"},
	{id: "layout.tiling", menu: "Layout"},
	{id: "layout.rotate", menu: "Layout"},
	{id: "layout.equalize", menu: "Layout"},
	{id: "layout.float", menu: "Layout"},
	{id: "layout.save", menu: "Layout"},
	{id: "layout.load", menu: "Layout"},
	{id: "layout.master.position", menu: "Layout"},
	{id: "layout.master.add", menu: "Layout"},
	{id: "layout.master.remove", menu: "Layout"},
	{id: "layout.master.swap", menu: "Layout"},
	{id: "layout.master.focus", menu: "Layout"},
	{id: "layout.scroll.width", menu: "Layout"},
	{id: "layout.scroll.max", menu: "Layout"},
	{id: "layout.scroll.consume", menu: "Layout"},
	{id: "layout.scroll.expel", menu: "Layout"},
	{id: "layout.scroll.moveLeft", menu: "Layout"},
	{id: "layout.scroll.moveRight", menu: "Layout"},
	{id: "layout.snap.left", menu: "Layout"},
	{id: "layout.snap.right", menu: "Layout"},
	{id: "layout.snap.full", menu: "Layout"},
	{id: "layout.snap.unsnap", menu: "Layout"},
	{id: "workspace.next", menu: "Workspace"},
	{id: "workspace.previous", menu: "Workspace"},
	{id: "workspace.new", menu: "Workspace"},
	{id: "workspace.1", menu: "Workspace"},
	{id: "workspace.2", menu: "Workspace"},
	{id: "workspace.3", menu: "Workspace"},
	{id: "workspace.4", menu: "Workspace"},
	{id: "workspace.5", menu: "Workspace"},
	{id: "workspace.6", menu: "Workspace"},
	{id: "workspace.7", menu: "Workspace"},
	{id: "workspace.8", menu: "Workspace"},
	{id: "workspace.9", menu: "Workspace"},
	{id: "pane.workspace.1", menu: "Workspace"},
	{id: "pane.workspace.2", menu: "Workspace"},
	{id: "pane.workspace.3", menu: "Workspace"},
	{id: "pane.workspace.4", menu: "Workspace"},
	{id: "pane.workspace.5", menu: "Workspace"},
	{id: "pane.workspace.6", menu: "Workspace"},
	{id: "pane.workspace.7", menu: "Workspace"},
	{id: "pane.workspace.8", menu: "Workspace"},
	{id: "pane.workspace.9", menu: "Workspace"},
	{id: "sidebar.toggle", menu: "View"},
	{id: "changes.toggle", menu: "View"},
	{id: "files.toggle", menu: "View"},
	{id: "rightSidebar.toggle", menu: "View"},
	{id: "text.bigger", menu: "View"},
	{id: "text.smaller", menu: "View"},
	{id: "text.reset", menu: "View"},
	{id: "quickTerminal.toggle", menu: "View", global: true},
	{id: "theme.pick", menu: "View"},
	{id: "theme.edit", menu: "View"},
	{id: "pane.color", menu: "Pane"},
	{id: "view.celebrate", menu: "View"},
}

func findMenuAction(id string) (menuAction, bool) {
	for _, m := range menuActions {
		if m.id == id {
			return m, true
		}
	}
	return menuAction{}, false
}

func guiAction(id string) string {
	if action, ok := config.GUIMenuIDs()[id]; ok {
		return action
	}
	return id
}

func (a *App) guiKeys(id string) []string {
	if a.tk.reg == nil {
		a.loadKeys()
	}
	if a.tk.reg == nil {
		return nil
	}
	return a.tk.reg.GetConfig().Keybindings.GUI[guiAction(id)]
}

func (a *App) actionKeys(id string) string {
	for _, k := range a.guiKeys(id) {
		if acc := acceleratorOf(k); acc != "" {
			return acc
		}
	}
	return ""
}

var accelNames = map[string]string{
	"enter": "Enter", "return": "Enter", "tab": "Tab", "space": "Space", "backspace": "Backspace", "delete": "Delete",
	"esc": "Escape", "escape": "Escape", "up": "Up", "down": "Down", "left": "Left", "right": "Right",
	"home": "Home", "end": "End", "pgup": "PageUp", "pageup": "PageUp", "pgdown": "PageDown", "pagedown": "PageDown",
	"insert": "Insert",
}

func acceleratorOf(key string) string {
	canon := config.CanonicalKey(config.ResolveMod(key))
	if canon == "" {
		return ""
	}
	parts := strings.Split(canon, "+")
	if strings.HasSuffix(canon, "++") {
		parts = append(parts[:len(parts)-2], "+")
	}
	base := parts[len(parts)-1]
	var out []string
	for _, m := range parts[:len(parts)-1] {
		switch m {
		case config.ModSuper:
			if runtime.GOOS == "darwin" {
				out = append(out, "Cmd")
			} else {
				out = append(out, "Super")
			}
		case config.ModCtrl:
			out = append(out, "Ctrl")
		case config.ModAlt:
			out = append(out, "Alt")
		case config.ModShift:
			out = append(out, "Shift")
		default:
			return ""
		}
	}
	switch {
	case accelNames[base] != "":
		base = accelNames[base]
	case len(base) > 1 && base[0] == 'f':
		base = strings.ToUpper(base)
	case len([]rune(base)) == 1:
		base = strings.ToUpper(base)
	default:
		return ""
	}
	return strings.Join(append(out, base), "+")
}

func configKeyOf(accel string) string {
	parts := strings.Split(accel, "+")
	if strings.HasSuffix(accel, "++") {
		parts = append(parts[:len(parts)-2], "+")
	}
	for i, p := range parts {
		switch strings.ToLower(p) {
		case "cmdorctrl", "commandorcontrol":
			parts[i] = config.ModToken
		case "command", "super", "meta", "win":
			parts[i] = "cmd"
		case "control":
			parts[i] = "ctrl"
		case "option":
			parts[i] = "alt"
		case "pageup":
			parts[i] = "pgup"
		case "pagedown":
			parts[i] = "pgdown"
		case "escape":
			parts[i] = "esc"
		default:
			parts[i] = strings.ToLower(p)
		}
	}
	return strings.Join(parts, "+")
}

func glyphs(accel string) string {
	if accel == "" {
		return ""
	}
	parts := strings.Split(accel, "+")
	key := parts[len(parts)-1]
	if key == "" && len(parts) > 1 {
		key = "+"
	}
	if runtime.GOOS != "darwin" {
		return words(parts[:len(parts)-1], key)
	}
	var ctrl, alt, shift, cmd bool
	for _, m := range parts[:len(parts)-1] {
		switch strings.ToLower(m) {
		case "cmdorctrl", "commandorcontrol", "cmd", "command", "super", "meta":
			cmd = true
		case "ctrl", "control":
			ctrl = true
		case "alt", "option":
			alt = true
		case "shift":
			shift = true
		}
	}
	var b strings.Builder
	if ctrl {
		b.WriteString("⌃")
	}
	if alt {
		b.WriteString("⌥")
	}
	if shift {
		b.WriteString("⇧")
	}
	if cmd {
		b.WriteString("⌘")
	}
	names := map[string]string{
		"enter": "↵", "return": "↵", "tab": "⇥", "space": "Space", "backspace": "⌫", "delete": "⌦",
		"escape": "⎋", "esc": "⎋", "up": "↑", "down": "↓", "left": "←", "right": "→",
		"home": "⇱", "end": "⇲", "pageup": "⇞", "pagedown": "⇟", "plus": "+",
	}
	if n, ok := names[strings.ToLower(key)]; ok {
		b.WriteString(n)
	} else {
		b.WriteString(strings.ToUpper(key))
	}
	return b.String()
}

func words(mods []string, key string) string {
	var ctrl, alt, shift, super bool
	for _, m := range mods {
		switch strings.ToLower(m) {
		case "cmdorctrl", "commandorcontrol", "ctrl", "control":
			ctrl = true
		case "cmd", "command", "super", "meta":
			super = true
		case "alt", "option":
			alt = true
		case "shift":
			shift = true
		}
	}
	var out []string
	if super && runtime.GOOS == "windows" {
		out = append(out, "Win")
	} else if super {
		out = append(out, "Super")
	}
	if ctrl {
		out = append(out, "Ctrl")
	}
	if alt {
		out = append(out, "Alt")
	}
	if shift {
		out = append(out, "Shift")
	}
	names := map[string]string{
		"enter": "Enter", "return": "Enter", "tab": "Tab", "space": "Space", "backspace": "Backspace", "delete": "Del",
		"escape": "Esc", "esc": "Esc", "up": "↑", "down": "↓", "left": "←", "right": "→",
		"home": "Home", "end": "End", "pageup": "PgUp", "pagedown": "PgDn", "plus": "+",
	}
	if n, ok := names[strings.ToLower(key)]; ok {
		key = n
	} else {
		key = strings.ToUpper(key)
	}
	return strings.Join(append(out, key), "+")
}

func (a *App) migrateShortcuts() {
	if len(a.set.Shortcuts) == 0 {
		return
	}
	cfg, err := config.LoadUserConfig()
	if err != nil || cfg == nil {
		a.toast(locales.ToastSaveSettingsFailed(errText(err)))
		return
	}
	gui := cfg.Keybindings.GUI
	for id, accel := range a.set.Shortcuts {
		if keys, ok := strings.CutPrefix(id, settings.UnbindShortcut); ok {
			key := configKeyOf(keys)
			for action, have := range gui {
				gui[action] = slices.DeleteFunc(slices.Clone(have), func(k string) bool { return config.SameKey(config.ResolveMod(k), config.ResolveMod(key)) })
			}
			continue
		}
		action, ok := config.GUIMenuIDs()[id]
		if !ok {
			continue
		}
		if accel == "" {
			gui[action] = []string{}
		} else {
			gui[action] = []string{configKeyOf(accel)}
		}
	}
	if _, err := config.SaveUserConfig(cfg); err != nil {
		a.toast(locales.ToastSaveSettingsFailed(err.Error()))
		return
	}
	a.set.Shortcuts = nil
	if err := settings.Save(a.set); err != nil {
		a.toast(locales.ToastSaveSettingsFailed(err.Error()))
	}
	a.reloadKeys()
}
