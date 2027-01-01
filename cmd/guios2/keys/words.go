package keys

import (
	"cmp"
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/commands"
	"github.com/Gaurav-Gosain/tuios/internal/config"
)

var menuTitles = map[string]string{
	"workspace": "Workspace", "window": "Window", "layout": "Layout", "minimize": "Minimize",
	"debug": "Debug", "tape": "Tape", "tuios": "tuios",
}

func (r *Router) menuTitle(menu string) string {
	if name, ok := strings.CutPrefix(menu, config.MenuSectionPrefix); ok {
		return r.cfg.Keybindings.MenuTitle(name)
	}
	return cmp.Or(menuTitles[menu], "Prefix")
}

func (r *Router) groups(menu string) []config.KeybindingGroup {
	if name, ok := strings.CutPrefix(menu, config.MenuSectionPrefix); ok {
		return config.MenuKeybindingGroups(&r.cfg.Keybindings, name, commands.Name)
	}
	var out []config.KeybindingGroup
	for _, g := range config.PrefixMenuGroups(r.reg, menu, config.MenuState{Daemon: true, Minimized: -1, Handles: r.Handles}) {
		g.Bindings = slices.DeleteFunc(slices.Clone(g.Bindings), func(b config.Keybinding) bool { return !r.Handles(b.Action) })
		if len(g.Bindings) == 0 {
			continue
		}
		if i := slices.IndexFunc(out, func(o config.KeybindingGroup) bool { return o.Title == g.Title }); i >= 0 {
			out[i].Bindings = append(out[i].Bindings, g.Bindings...)
			continue
		}
		out = append(out, g)
	}
	return out
}
