// Package actions is what guios can do from its command palette, its menus
// and its keys, and the registry that runs each entry.
//
// The entries come from the table that guios shares with the terminal client
// (internal/commands), in its order and under its names, and from the
// commands of the user's config. An entry runs when a handler is registered
// for it (Registry.Handle) or when the tuios key router takes its action. An
// entry that nothing runs is not shown.
package actions

import (
	"cmp"
	"slices"
	"strings"
	"sync"

	"github.com/Gaurav-Gosain/tuios/internal/commands"
	"github.com/Gaurav-Gosain/tuios/internal/config"
)

// Entry is one thing guios can do.
type Entry struct {
	// ID names the entry: a guios menu id ("session.new"), a tuios action
	// or "command:" and a command's action.
	ID string
	// Action is the tuios action of the entry, "" for none.
	Action string
	// Title is what the palette shows, Also other words it is found by (with
	// the short name that the menus use), and
	// Hint what stands where the key goes.
	Title, Also, Hint string
	// Group is the palette section of the entry.
	Group string
	// Danger marks an entry that ends work, as closing a session.
	Danger bool
	// Desktop marks an entry the terminal client does not have.
	Desktop bool
	// Hidden keeps the entry out of the palette.
	Hidden bool

	command *commands.Command
}

// Left holds the commands of the terminal that guios does not offer, and why.
var Left = map[string]string{
	"command_line":            "guios has no command line of its own. A pane runs the same commands.",
	"screenshot":              "The daemon takes pictures of a window. The choice of a region is terminal drawing.",
	"screenshot_screen":       "The daemon takes pictures of a window. guios has no picture of its whole window yet.",
	"record_screen":           "The recorder reads terminal frames. guios draws its own.",
	"record_mark":             "It needs the screen recording.",
	"toggle_shared_borders":   "Windows on a desktop stand apart with a gap and have no shared border.",
	"toggle_time_marks":       "The marks come from the terminal client's own screen. guios does not draw them yet.",
	"use_simple_controls":     "guios does not switch the control profile yet.",
	"use_keyboard_controls":   "guios does not switch the control profile yet.",
	"look_picker":             "guios has dark and light, not the looks of the terminal.",
	"share_look":              "It shares a look of the terminal.",
	"prefix_new_task":         "guios starts a task with Agents: start an agent.",
	"open_locate":             "guios has no list of locations yet.",
	"search_help":             "guios does not search the help pages yet.",
	"release_notes":           "guios does not show the release notes yet.",
	"debug_prefix_logs":       "guios keeps no log of its own to show.",
	"hints_all_panes":         "guios labels the text of one window at a time.",
	"open_path_here":          "guios opens a far file from Files.",
	"toggle_spotlight":        "guios has no beam yet.",
	"debug_prefix_animations": "guios follows the reduce motion setting of the system.",
	"prefix_exit_mode":        "guios has no window management mode. Keys go to the window or follow the leader.",
	"edit_scrollback":         "guios does not open the scrollback in an editor yet.",
	"dispatch_pause":          "The daemon takes this only from a person at a terminal client.",
	"dispatch_resume":         "The daemon takes this only from a person at a terminal client.",
}

var catalog = sync.OnceValue(func() []Entry {
	shared, desktop := commands.All(), commands.Desktop()
	rows := make([]Entry, 0, len(shared)+len(desktop))
	for i, table := range [][]commands.Command{shared, desktop} {
		for j := range table {
			c := &table[j]
			_, left := Left[c.ID]
			also := c.Also
			if c.Label != "" {
				also = strings.TrimSpace(also + " " + c.Label)
			}
			rows = append(rows, Entry{ID: cmp.Or(c.Menu, c.ID), Action: c.Action, Title: c.Name, Also: also, Hint: c.Hint,
				Group: c.Group, Danger: c.Ends, Desktop: i == 1, Hidden: left || c.MenuOnly, command: c})
		}
	}
	return rows
})

// Catalog returns every entry of the shared table, in its order. Commands of
// the config come from Commands. The caller must not change it.
func Catalog() []Entry { return catalog() }

// Applies reports whether guios offers the entry in the state f.
func (e *Entry) Applies(f commands.Facts) bool { return e.command == nil || e.command.Applies(f) }

// Names returns the actions and ids that run the entry.
func (e *Entry) Names() []string {
	var out []string
	for _, n := range []string{e.ID, e.Action, config.GUIMenuIDs()[e.ID]} {
		if n != "" && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

// TitleOf returns the name of a menu id or a tuios action.
func TitleOf(id string) string {
	if c := commands.Lookup(id); c != nil {
		return c.Name
	}
	action := config.CanonicalAction(id)
	if c := commands.Lookup(action); c != nil {
		return c.Name
	}
	if d := config.GUIActionDescriptions()[action]; d != "" {
		return d
	}
	if d := config.ActionDescriptions()[action]; d != "" {
		return d
	}
	return strings.ReplaceAll(action, "_", " ")
}

// LabelOf returns the short name of a menu id or a tuios action, for a menu
// that is already about the window.
func LabelOf(id string) string {
	if c := commands.Lookup(id); c != nil && c.Label != "" {
		return c.Label
	}
	return TitleOf(id)
}

// Commands returns an entry for each command of the config
// ([[keybindings.command]]), id "command:" and its action.
func Commands(cfg *config.UserConfig) []Entry {
	if cfg == nil {
		return nil
	}
	var out []Entry
	for _, c := range cfg.Keybindings.Commands() {
		out = append(out, Entry{ID: "command:" + c.Action(), Action: c.Action(), Title: c.Label(), Group: "Commands"})
	}
	return out
}
