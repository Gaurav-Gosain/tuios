package keys

import (
	"regexp"
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/internal/config"
)

var windowWord = regexp.MustCompile(`\b[Ww]indows?\b`)

func paneDesc(action, desc string) string {
	if action == "screenshot_window" || strings.Contains(desc, "window mode") || strings.Contains(desc, "window management") {
		return desc
	}
	return windowWord.ReplaceAllStringFunc(desc, func(w string) string {
		p := "pane"
		if w[0] == 'W' {
			p = "Pane"
		}
		if strings.HasSuffix(w, "s") {
			p += "s"
		}
		return p
	})
}

func bindingWords(b config.Keybinding) string {
	switch b.Action {
	case "prefix_new_window", "window_prefix_new":
		return locales.ActionNewPane()
	case "prefix_close_window", "window_prefix_close":
		return locales.PaneClose()
	case "prefix_rename_window", "window_prefix_rename":
		return locales.KeysRenamePane()
	case "prefix_next_window":
		return locales.KeysNextPrevPane()
	case "window_prefix_next":
		return locales.ActionNextPane()
	case "window_prefix_prev":
		return locales.ActionPreviousPane()
	case "prefix_select_0":
		return locales.KeysJumpPane()
	case "prefix_split_horizontal", "split_horizontal":
		return locales.ActionSplitDown()
	case "prefix_split_vertical", "split_vertical":
		return locales.ActionSplitRight()
	case "workspace_prefix_move_1":
		return locales.MenuMovePaneToWorkspace()
	case "minimize_window", "minimize_prefix_focused":
		return locales.KeysMinimizePane()
	case "minimize_prefix_restore_1":
		if i := strings.IndexByte(b.Description, '('); i > 0 {
			return locales.KeysRestorePane() + " " + b.Description[i:]
		}
		return locales.KeysRestorePane()
	case "snap_corner_1":
		return locales.KeysSnapPane()
	case "prefix_window":
		return locales.KeysMenuWindow()
	case "resize_width_50":
		return locales.KeysPaneWidth()
	case "resize_height_50":
		return locales.KeysPaneHeight()
	}
	return paneDesc(b.Action, b.Description)
}

func groupWords(title string) string {
	if title == "Windows" {
		return locales.KeysGroupPanes()
	}
	return title
}

func (r *Router) menuTitle(menu string) string {
	if name, ok := strings.CutPrefix(menu, config.MenuSectionPrefix); ok {
		return r.cfg.Keybindings.MenuTitle(name)
	}
	switch menu {
	case "workspace":
		return locales.KeysMenuWorkspace()
	case "window":
		return locales.KeysMenuWindow()
	case "layout":
		return locales.KeysMenuLayout()
	case "minimize":
		return locales.KeysMenuMinimize()
	}
	return locales.KeysMenuPrefix()
}

func (r *Router) groups(menu string) []config.KeybindingGroup {
	if name, ok := strings.CutPrefix(menu, config.MenuSectionPrefix); ok {
		return config.MenuKeybindingGroups(&r.cfg.Keybindings, name)
	}
	var out []config.KeybindingGroup
	for _, g := range config.PrefixMenuGroups(r.reg, menu, config.MenuState{Daemon: true, Minimized: -1}) {
		if r.opts.Supports != nil {
			kept := g.Bindings[:0:0]
			for _, b := range g.Bindings {
				if r.opts.Supports(b.Action) {
					kept = append(kept, b)
				}
			}
			g.Bindings = kept
		}
		if len(g.Bindings) == 0 {
			continue
		}
		g.Title = groupWords(g.Title)
		if i := slices.IndexFunc(out, func(o config.KeybindingGroup) bool { return o.Title == g.Title }); i >= 0 {
			out[i].Bindings = append(out[i].Bindings, g.Bindings...)
			continue
		}
		out = append(out, g)
	}
	return out
}
