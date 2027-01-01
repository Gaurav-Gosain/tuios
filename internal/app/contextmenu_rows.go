package app

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/commands"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/invisible"
)

type menuFact uint64

const (
	mfSelection menuFact = 1 << iota
	mfCanPaste
	mfCanSplit
	mfScratch
	mfCanAccent
	mfRestorable
	mfMinimized
	mfWsCurrent
	mfWsEmpty
	mfAttached
	mfOthers
	mfDeletable
	mfNoWorktree
	mfHeadRepo
	mfCollapsed
	mfNoRepoRoot
	mfFirst
	mfLast
	mfRestart
	mfUp
	mfDir
	mfNamed
	mfOn
	mfTarget
	mfCanOpen
	mfClipEmpty
	mfNoFocus
	mfFar
	mfFarMenu
	mfLocked
	mfReadOnly
	mfHostFar
	mfHostOff
	mfHostMuted
)

func is(c bool, v menuFact) menuFact {
	if c {
		return v
	}
	return 0
}

type menuFacts struct {
	bits menuFact
	pos  int
}

type rowCond struct {
	all, none menuFact
	not       bool
}

func (c rowCond) holds(f menuFact) bool {
	return (f&c.all == c.all && f&c.none == 0) != c.not
}

type menuRow struct {
	action, icon, label string
	group               string
	show, dim           rowCond
	warn                bool
	when                []map[string]any
}

var sep = menuRow{action: config.MenuSeparator}

var (
	menuFoldRows = []menuRow{
		{action: "repo_toggle_fold", icon: glyphDown, label: "Unfold group", show: rowCond{all: mfHeadRepo | mfCollapsed}},
		{action: "repo_toggle_fold", icon: glyphUp, label: "Fold group", show: rowCond{all: mfHeadRepo, none: mfCollapsed}},
	}
	menuPaneRows = []menuRow{
		{action: "copy_selection", icon: glyphCopy, label: "Copy selection", dim: rowCond{none: mfSelection}},
		{action: "paste_clipboard", icon: glyphPaste, label: "Paste", dim: rowCond{none: mfCanPaste}},
		sep,
		{action: "split_vertical", icon: glyphSplitV, label: "Split right", dim: rowCond{none: mfCanSplit}},
		{action: "split_horizontal", icon: glyphSplitH, label: "Split down", dim: rowCond{none: mfCanSplit}},
		sep,
		{action: "rename_window", icon: glyphRename, label: "Rename"},
		{action: "set_accent", icon: glyphColor, label: "Accent color", group: "accent", dim: rowCond{none: mfCanAccent}},
		{action: config.OpenMenuPrefix + "move_to", icon: glyphMove, label: "Move to", group: "move_to", dim: rowCond{all: mfScratch}},
		{action: "toggle_zoom", icon: glyphZoom, label: "Toggle zoom"},
		{action: "screenshot_window", icon: glyphCamera, label: "Screenshot this window"},
		{action: "minimize_window", icon: glyphMinimize, label: "Minimize", dim: rowCond{all: mfScratch}},
		{action: "close_window", icon: glyphClose, label: "Close window", warn: true},
	}
	menuSelectionRows = []menuRow{
		{action: "copy_selection", icon: glyphCopy, label: "Copy selection"},
		{action: "paste_clipboard", icon: glyphPaste, label: "Paste"},
		{action: "clear_selection", icon: glyphClear, label: "Clear selection"},
	}
	menuDockItemRows = []menuRow{
		{action: "restore_minimized_{pos}", icon: glyphRestore, label: "Restore", dim: rowCond{none: mfRestorable}},
		{action: "restore_all", icon: glyphRestore, label: "Restore all"},
	}
	menuWorkspaceRows = []menuRow{
		{action: "workspace_pill_switch", icon: glyphSwitch, label: "Switch to", dim: rowCond{all: mfWsCurrent}},
		{action: "workspace_prefix_rename", icon: glyphRename, label: "Rename"},
		sep,
		{action: "close_workspace", icon: glyphClose, label: "Close", dim: rowCond{all: mfWsEmpty}, warn: true},
	}
	menuDockRows = []menuRow{
		{action: "new_window", icon: glyphNew, label: "New window"},
		{action: "toggle_tiling", icon: glyphTiling, label: "Toggle tiling"},
		{action: "restore_all", icon: glyphRestore, label: "Restore all", dim: rowCond{none: mfMinimized}},
	}
	menuDesktopRows = []menuRow{
		{action: "new_window", icon: glyphNew, label: "New window"},
		{action: "toggle_tiling", icon: glyphTiling, label: "Toggle tiling"},
		sep,
		{action: "command_palette", icon: glyphPalette, label: "Command palette"},
		{action: "open_settings", icon: glyphSettings, label: "Settings"},
		{action: "toggle_help", icon: glyphHelp, label: "Help"},
	}
	menuSessionRows = slices.Concat([]menuRow{
		{action: "rename_session", icon: glyphRename, label: "Rename"},
		{action: "set_session_accent", icon: glyphColor, label: "Session color"},
		{action: "set_note", icon: glyphRename, label: "Note..."},
		{action: "prefix_detach", icon: glyphDetach, label: "Detach", dim: rowCond{none: mfAttached}},
		{action: "prefix_session_switcher", icon: glyphSwitch, label: "Switch session..."},
		{action: "prefix_workspace_switcher", icon: glyphSwitch, label: "Switch workspace...", dim: rowCond{none: mfAttached}},
		{action: "session_new_worktree", icon: glyphNew, label: "New worktree...", dim: rowCond{all: mfNoWorktree}},
		{action: "session_unlock_worktree", icon: glyphRestore, label: "Unlock worktree...", show: rowCond{all: mfLocked}},
	}, menuFoldRows, []menuRow{
		sep,
		{action: "kill_session", icon: glyphClose, label: "Kill session", show: rowCond{none: mfAttached}, warn: true},
		{action: "kill_session_next", icon: glyphClose, label: "Kill session, go to next", show: rowCond{all: mfAttached}, dim: rowCond{none: mfOthers}, warn: true},
		{action: "kill_session_quit", icon: glyphClose, label: "Kill session and quit", show: rowCond{all: mfAttached, none: mfDeletable}, warn: true},
		{action: "prefix_close_session", icon: glyphClose, label: "Kill session and quit", show: rowCond{all: mfAttached | mfDeletable}, warn: true},
	})
	menuRepoRows = slices.Concat([]menuRow{
		{action: "repo_new_worktree", icon: glyphNew, label: "New worktree...", dim: rowCond{all: mfNoRepoRoot}},
	}, menuFoldRows)
	menuMachineRows = []menuRow{
		{action: "reorder_up", icon: glyphUp, label: "Move up", dim: rowCond{all: mfFirst}},
		{action: "reorder_down", icon: glyphDown, label: "Move down", dim: rowCond{all: mfLast}},
		{action: config.MenuSeparator, show: rowCond{all: mfHostFar}},
		{action: "host_disconnect", icon: glyphUnlink, label: "Disconnect", show: rowCond{all: mfHostFar, none: mfHostOff}},
		{action: "host_connect", icon: glyphLink, label: "Connect", show: rowCond{all: mfHostFar | mfHostOff}},
		{action: "host_mute", icon: glyphMute, label: "Mute in the Inbox", show: rowCond{all: mfHostFar, none: mfHostMuted}},
		{action: "host_unmute", icon: glyphUnmute, label: "Unmute in the Inbox", show: rowCond{all: mfHostFar | mfHostMuted}},
		{action: config.MenuSeparator, show: rowCond{all: mfRestart}},
		{action: "restart_daemon", icon: glyphRestore, label: "Restart the daemon", show: rowCond{all: mfRestart}},
	}
	menuPathRows = []menuRow{
		{action: "path_preview", icon: glyphPreview, label: "Preview", dim: rowCond{none: mfCanOpen}},
		{action: "path_edit", icon: glyphFile, label: "Open in editor", dim: rowCond{all: mfFar, none: mfFarMenu}},
		{action: "path_open_system", icon: glyphFile, label: "Open with system app", show: rowCond{none: mfReadOnly}, dim: rowCond{none: mfOn}},
		{action: "path_open_system", icon: glyphFile, label: "Open a read-only copy here", show: rowCond{all: mfReadOnly}, dim: rowCond{none: mfOn}},
		{action: "path_copy_here", icon: glyphCopy, label: "Copy to this machine...", show: rowCond{all: mfFar | mfFarMenu}, dim: rowCond{none: mfTarget}},
		{action: "path_reveal", icon: glyphFolder, label: "Show in Files", dim: rowCond{all: mfFar, none: mfFarMenu}},
		sep,
		{action: "path_copy", icon: glyphCopy, label: "Copy path"},
		{action: "path_copy_far", icon: glyphCopy, label: "Copy host:path", show: rowCond{all: mfFar | mfFarMenu}},
	}
	menuURLRows = []menuRow{
		{action: "url_open", icon: glyphLink, label: "Open in browser", dim: rowCond{none: mfOn}},
		{action: "url_forward", icon: glyphLink, label: "Forward port", show: rowCond{all: mfFar}},
		sep,
		{action: "url_copy", icon: glyphCopy, label: "Copy URL"},
	}
	menuFileRows = []menuRow{
		{action: "file_open", icon: glyphUp, label: "Go up", show: rowCond{all: mfUp}, dim: rowCond{none: mfCanOpen}},
		{action: "file_open", icon: glyphFolder, label: "Open folder", show: rowCond{all: mfDir | mfNamed, none: mfUp}, dim: rowCond{none: mfCanOpen}},
		{action: "file_open", icon: glyphCopy, label: "Copy path", show: rowCond{all: mfNamed, none: mfUp | mfDir}, dim: rowCond{none: mfCanOpen}},
		{action: "file_open", icon: glyphFile, label: "Open", show: rowCond{none: mfUp | mfNamed}, dim: rowCond{none: mfCanOpen}},
		{action: "file_quick_look", icon: glyphPreview, label: "Preview", show: rowCond{all: mfNamed, none: mfUp}, dim: rowCond{none: mfCanOpen}},
		{action: "file_edit", icon: glyphFile, label: "Edit", show: rowCond{all: mfNamed, none: mfUp | mfDir}, dim: rowCond{none: mfCanOpen}},
		{action: "file_open_system", icon: glyphFile, label: "Open with system", show: rowCond{all: mfNamed, none: mfUp}, dim: rowCond{none: mfCanOpen}},
		{action: "file_copy_path", icon: glyphCopy, label: "Copy path", show: rowCond{all: mfNamed | mfDir, none: mfUp}, dim: rowCond{none: mfCanOpen}},
		sep,
		{action: "file_copy", icon: glyphCopy, label: "Copy", dim: rowCond{none: mfTarget}},
		{action: "file_cut", icon: glyphCut, label: "Cut", dim: rowCond{none: mfTarget}},
		{action: "file_paste", icon: glyphPaste, label: "Paste", dim: rowCond{all: mfOn, none: mfClipEmpty, not: true}},
		{action: "file_send", icon: glyphCopy, label: "Send to host", dim: rowCond{none: mfTarget}},
		{action: "file_insert_path", icon: glyphPaste, label: "Paste path in pane", dim: rowCond{all: mfNamed, none: mfUp | mfNoFocus, not: true}},
		sep,
		{action: "file_create", icon: glyphNew, label: "New file or folder", dim: rowCond{none: mfOn}},
		{action: "file_rename", icon: glyphRename, label: "Rename", dim: rowCond{none: mfTarget}},
		{action: "file_delete", icon: glyphClose, label: "Delete", dim: rowCond{none: mfTarget}, warn: true},
		{action: "file_delete_forever", icon: glyphClose, label: "Delete for good", dim: rowCond{none: mfTarget}, warn: true},
	}
)

func shippedRows(name string) []menuRow {
	switch name {
	case "pane":
		return menuPaneRows
	case "selection":
		return menuSelectionRows
	case "dock_item":
		return menuDockItemRows
	case "workspace":
		return menuWorkspaceRows
	case "dock":
		return menuDockRows
	case "desktop":
		return menuDesktopRows
	case "session":
		return menuSessionRows
	case "repo":
		return menuRepoRows
	case "machine":
		return menuMachineRows
	case "file":
		return menuFileRows
	case "path":
		return menuPathRows
	case "url":
		return menuURLRows
	}
	return nil
}

const menuDepthMax = 8

func (m *OS) menuRowsFor(name string) []menuRow {
	rows := shippedRows(name)
	if m.UserConfig == nil {
		return rows
	}
	if entries, _, ok := m.UserConfig.MenuRows(name); ok {
		return m.menuRowsOf(name, entries)
	}
	spec, ok := m.UserConfig.Menus[name]
	if !ok {
		return rows
	}
	if items, set := spec.MenuItems(); set {
		return m.menuRowsOf(name, items)
	}
	var kept []menuRow
	at := -1
	for _, r := range rows {
		if !slices.Contains(spec.Remove, strings.TrimSuffix(r.action, "{pos}")) {
			kept = append(kept, r)
			if r.action == spec.After {
				at = len(kept)
			}
		}
	}
	if at < 0 {
		at = len(kept)
	}
	return slices.Concat(kept[:at], m.menuRowsOf(name, spec.MenuAdd()), kept[at:])
}

func (m *OS) menuRowsOf(name string, entries []config.MenuEntry) []menuRow {
	var out []menuRow
	for _, e := range entries {
		if e.Sep {
			out = append(out, sep)
			continue
		}
		n := len(out)
		switch {
		case e.Menu != "":
			_, label, _ := m.UserConfig.MenuRows(e.Menu)
			if label == "" {
				label = e.Menu
			}
			out = append(out, menuRow{action: e.RowAction(), icon: glyphSwitch, label: label})
		case strings.HasPrefix(e.Action, config.UserActionPrefix):
			out = m.appendUserRow(out, name, e.Action)
		default:
			for _, r := range shippedRows(name) {
				if strings.TrimSuffix(r.action, "{pos}") == e.Action {
					out = append(out, r)
				}
			}
			if spec, ok := config.LookupAction(e.Action); len(out) == n && ok {
				label := cmp.Or(commands.SharedName(e.Action), spec.Desc, e.Action)
				out = append(out, menuRow{action: e.Action, label: label})
			}
		}
		for i := n; i < len(out); i++ {
			out[i].group = ""
			if e.Label != "" {
				out[i].label = e.Label
			}
			out[i].label = invisible.Strip(printableTitle(out[i].label))
			if e.When != nil {
				out[i].when = append(slices.Clone(out[i].when), e.When)
			}
		}
	}
	return out
}

func (m *OS) appendUserRow(out []menuRow, name, action string) []menuRow {
	a, ok := m.UserConfig.UserActionFor(action)
	if !ok {
		c, ok := m.UserConfig.Keybindings.CommandFor(config.CommandActionPrefix + strings.TrimPrefix(action, config.UserActionPrefix))
		if !ok {
			return out
		}
		a.Label = c.Label()
	}
	targets := a.Targets
	if len(targets) == 0 {
		targets = []string{"pane"}
	}
	if config.IsMenuTarget(name) && !slices.Contains(targets, name) {
		return out
	}
	r := menuRow{action: action, label: a.DisplayLabel()}
	if a.When != nil {
		r.when = []map[string]any{a.When}
	}
	return append(out, r)
}

func (m *OS) buildMenu(name string, f menuFacts) []ContextMenuItem {
	var out []ContextMenuItem
	var user map[string]string
	for _, r := range m.menuRowsFor(name) {
		if !r.show.holds(f.bits) {
			continue
		}
		if r.when != nil && user == nil {
			user = m.userFacts()
		}
		found := false
		for _, w := range r.when {
			if !config.WhenMatches(w, user) {
				found = true
				break
			}
		}
		if found {
			continue
		}
		if r.action == config.MenuSeparator {
			if len(out) > 0 && !out[len(out)-1].Sep {
				out = append(out, separator())
			}
			continue
		}
		action, ok := strings.CutSuffix(r.action, "{pos}")
		if ok {
			action += strconv.Itoa(f.pos + 1)
			if f.bits&mfRestorable == 0 {
				action = ""
			}
		}
		icon := r.icon
		if icon == "" {
			icon = " "
		}
		it := m.item(icon, r.label, action, r.dim != rowCond{} && r.dim.holds(f.bits))
		it.Warn = r.warn
		switch r.group {
		case "move_to":
			it.Hint = ""
			it.children = m.moveMenuItems()
		case "accent":
			it = ContextMenuItem{Icon: it.Icon, Label: it.Label, Action: config.OpenMenuAction(r.group), Dim: it.Dim, children: m.accentMenuItems(it)}
		}
		out = append(out, it)
	}
	if n := len(out); n > 0 && out[n-1].Sep {
		out = out[:n-1]
	}
	return out
}

func (m *OS) userFacts() map[string]string {
	f := map[string]string{"host": m.AttachedHost, "has_selection": "false"}
	if w := m.GetFocusedWindow(); w != nil {
		f["program"], f["agent_state"], f["harness"] = w.ForegroundCmd, w.AgentState, w.AgentHarness
		f["has_selection"] = strconv.FormatBool(w.HasSelection())
	}
	return f
}

func (m *OS) dockItemRows(pos int) []ContextMenuItem {
	return m.buildMenu("dock_item", menuFacts{bits: is(pos >= 0 && pos < 9, mfRestorable), pos: pos})
}

func (m *OS) menu(name string, bits menuFact) []ContextMenuItem {
	return m.buildMenu(name, menuFacts{bits: bits})
}

// OpenSubmenu keeps the parent selection and target while its child is active.
func (m *OS) OpenSubmenu(name string) {
	m.openSubmenu(m.menuFrom, name)
}

func (m *OS) openSubmenu(from *ContextMenu, name string) {
	if from == nil {
		return
	}
	from.cancelHover()
	m.ContextMenu = from
	if from.depth >= menuDepthMax || !from.selectable(from.List.Cursor) || config.IsMenuTarget(name) {
		return
	}
	it := from.Items[from.List.Cursor]
	cm := *from
	cm.parent = from
	cm.depth++
	cm.drawn = false
	cm.Title, cm.Items = it.Label, it.children
	if cm.Items == nil {
		if m.UserConfig == nil {
			return
		}
		_, title, ok := m.UserConfig.MenuRows(name)
		if !ok {
			return
		}
		if title != "" {
			cm.Title = invisible.Strip(printableTitle(title))
		}
		cm.Items = m.menu(name, 0)
	}
	if len(cm.Items) == 0 {
		return
	}
	cm.ScrollFrom = 0
	cm.home()
	m.ContextMenu = &cm
}

// ContextMenuBack returns to the parent or dismisses the root on Escape.
func (m *OS) ContextMenuBack(escape bool) {
	m.ContextMenu.cancelHover()
	if cm := m.ContextMenu; cm != nil && (cm.parent != nil || escape) {
		m.ContextMenu = cm.parent
	}
}
