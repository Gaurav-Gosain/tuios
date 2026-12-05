package app

import (
	"sort"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

// TestSettingsPanelReachesEveryOption is the guard this branch was opened for.
//
// The panel was hand-written and had drifted to 54 rows against a registry of
// 91 options: everything added after a row was last written was reachable by an
// agent over the control protocol and by a person only by editing the file.
// Nothing failed when the two parted, because nothing tied them together.
//
// This is that tie. An option with no row and no entry in settingsUIExcluded
// fails here, so an option cannot be added in future without someone deciding,
// in this file, how a person reaches it.
func TestSettingsPanelReachesEveryOption(t *testing.T) {
	m := &OS{Settings: config.Global, Width: 120, Height: 40, SidebarAgentsSeen: true}
	open := true
	m.settingsAgentsOpen = &open

	reached := map[string]string{}
	for _, cat := range m.settingsCategories() {
		for _, item := range cat.Items {
			if item.Path == "" {
				continue
			}
			if where, dup := reached[item.Path]; dup {
				t.Errorf("option %q has a row under both %q and %q; one value, two controls",
					item.Path, where, cat.Name)
			}
			reached[item.Path] = cat.Name
		}
	}

	var missing []string
	for _, o := range config.Options() {
		if _, ok := reached[o.Path]; ok {
			if reason, excluded := settingsUIExcluded[o.Path]; excluded {
				t.Errorf("option %q has a row and is also excluded (%q); drop the exclusion",
					o.Path, reason)
			}
			continue
		}
		if _, excluded := settingsUIExcluded[o.Path]; excluded {
			continue
		}
		missing = append(missing, o.Path)
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("%d config option(s) cannot be reached from the settings page:\n  %s\n\n"+
			"Add a row in settingsCategories (usually one opt(%q) line), or name the path in\n"+
			"settingsUIExcluded with the reason a person does not need one.",
			len(missing), strings.Join(missing, "\n  "), missing[0])
	}

	for path := range settingsUIExcluded {
		if _, ok := config.LookupOption(path); !ok {
			t.Errorf("settingsUIExcluded names %q, which the registry no longer carries", path)
		}
	}
}

var settingsUIExcluded = map[string]string{
	"mermaid.theme":      "read only by tuios mermaid, which takes --theme too",
	"mermaid.background": "read only by tuios mermaid, which takes --background too",

	"appearance.sidebar_enabled":         "alias of appearance.sidebar.enabled",
	"appearance.sidebar_position":        "alias of appearance.sidebar.position",
	"appearance.sidebar_width":           "alias of appearance.sidebar.width",
	"appearance.sidebar_show_windows":    "alias of appearance.sidebar.show_windows",
	"appearance.sidebar_show_glyphs":     "alias of appearance.sidebar.show_glyphs",
	"appearance.sidebar_show_counts":     "alias of appearance.sidebar.show_counts",
	"appearance.sidebar.workspaces":      "no longer used: panes name their own workspace, and switching lives on the dock and alt+1..9",
	"appearance.animations_enabled":      "replaced by appearance.motion (false is none)",
	"appearance.workspace_transition":    "old name of motion.workspace",
	"appearance.workspace_transition_ms": "old name of motion.workspace_ms",
	"appearance.zoom_animation":          "old name of motion.zoom",

	"appearance.sidebar.show_windows": "folded into appearance.sidebar.sections; the Sections editor is the row",
	"appearance.sidebar.show_agents":  "folded into appearance.sidebar.sections; the Sections editor is the row",
	"appearance.hide_clock":           "the positive spelling appearance.show_clock has the row",

	"notifications.agent.command":       "a shell command the host runs; not for a panel any client can open",
	"appearance.selection.copy_command": "a shell command the host runs on each yank; not for a panel any client can open",

	"screenshot.directory": "a server-side write path; not for a panel any client can open",
	"screenshot.font_file": "a server-side read path; not for a panel any client can open",
}

// TestSettingsPanelReachesEveryFileKey extends the guard to the keys of
// config.toml that the option registry does not carry. A file key has a row,
// a row that covers it, or a FileOnly reason in internal/config/file_keys.go.
// fileKeysAwaitingUI is the list the settings page does not reach yet. It may
// only shrink: a key that gets a row must leave it, and a new key may not
// join it. fileKeysAwaitingUILen pins its size, so a key that joins it has to
// raise the number in the same diff, where a review sees it.
//
// Negative control: drop "profile" from the Covers of the Simple controls row.
// The key then has no row and is not in fileKeysAwaitingUI, and this fails.
func TestSettingsPanelReachesEveryFileKey(t *testing.T) {
	m := &OS{Settings: config.Global, Width: 120, Height: 40, SidebarAgentsSeen: true, UserConfig: config.DefaultConfig()}
	open := true
	m.settingsAgentsOpen = &open

	reached := map[string]string{}
	for _, cat := range m.settingsCategories() {
		for _, item := range cat.Items {
			for _, p := range append([]string{item.Path}, item.Covers...) {
				if p != "" {
					reached[p] = cat.Name
				}
			}
		}
	}

	var missing []string
	for _, k := range config.FileKeys() {
		_, row := reached[k.Path]
		waits := fileKeysAwaitingUI[k.Path]
		switch {
		case k.FileOnly != "" && (row || waits):
			t.Errorf("file key %q is FileOnly (%s) and also has a row or waits for one", k.Path, k.FileOnly)
		case k.FileOnly != "":
		case row && waits:
			t.Errorf("file key %q has a row under %q; take it out of fileKeysAwaitingUI", k.Path, reached[k.Path])
		case !row && !waits:
			missing = append(missing, k.Path)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("%d file key(s) cannot be reached from the settings page:\n  %s\n\n"+
			"Give each a row that names it in Covers (with an empty Path, since\n"+
			"TestSettingsPageSetsNoFileKey refuses a row whose Path is a file key),\n"+
			"or a FileOnly reason in internal/config/file_keys.go.",
			len(missing), strings.Join(missing, "\n  "))
	}
	if n := len(fileKeysAwaitingUI); n != fileKeysAwaitingUILen {
		t.Errorf("fileKeysAwaitingUI holds %d keys and fileKeysAwaitingUILen says %d.\n"+
			"Lower fileKeysAwaitingUILen when a key leaves the list. A new key gets a row\n"+
			"or a FileOnly reason instead of a place on the list.", n, fileKeysAwaitingUILen)
	}
	for path := range fileKeysAwaitingUI {
		if _, ok := config.LookupFileKey(path); !ok {
			t.Errorf("fileKeysAwaitingUI names %q, which is not a file key", path)
		}
	}
}

const fileKeysAwaitingUILen = 135

var fileKeysAwaitingUI = map[string]bool{
	"workspaces.base_index":                  true,
	"keybindings.preset":                     true,
	"keybindings.leader_key":                 true,
	"keybindings.leader_twice":               true,
	"keybindings.keyboard_layout":            true,
	"keybindings.option_glyphs":              true,
	"keybindings.lock":                       true,
	"keybindings.nest_exit_key":              true,
	"keybindings.repeat":                     true,
	"daemon.agent_binaries":                  true,
	"daemon.single_client":                   true,
	"daemon.ssh_agent":                       true,
	"daemon.display":                         true,
	"daemon.respond_from_shell":              true,
	"hosts.NAME.connect_timeout":             true,
	"hosts.NAME.command":                     true,
	"hosts.NAME.ssh_options":                 true,
	"hosts.NAME.repos_root":                  true,
	"hosts.NAME.tailscale_login":             true,
	"hosts.NAME.allow":                       true,
	"hosts.NAME.hold_mail":                   true,
	"hosts.NAME.hosted_grace":                true,
	"hosts.NAME.files_roots":                 true,
	"hosts.NAME.files_read_roots":            true,
	"hosts.NAME.files_min_free":              true,
	"hosts.NAME.files_max_entries":           true,
	"tailscale.enabled":                      true,
	"tailscale.addr":                         true,
	"tailscale.user":                         true,
	"tailscale.users":                        true,
	"tailscale.os":                           true,
	"tailscale.offline":                      true,
	"tailscale.self":                         true,
	"tailscale.shared":                       true,
	"tailscale.include":                      true,
	"tailscale.exclude":                      true,
	"tailscale.max":                          true,
	"tailscale.socket":                       true,
	"agents.herdr_protocol":                  true,
	"agents.host_program_status":             true,
	"agents.silent_after":                    true,
	"agents.approvals.enabled":               true,
	"agents.approvals.hold_seconds":          true,
	"agents.approvals.hold_plans":            true,
	"agents.approvals.risk.builtin":          true,
	"agents.approvals.risk.panes_may_allow":  true,
	"agents.approvals.risk.rule":             true,
	"agents.permissions.mode":                true,
	"agents.permissions.grants":              true,
	"agents.recap.mode":                      true,
	"agents.recap.away":                      true,
	"agents.recap.test_patterns":             true,
	"agents.queue.max":                       true,
	"agents.mail.wake":                       true,
	"agents.mail.questions_to_parent":        true,
	"agents.mail.archive":                    true,
	"agents.checkpoints.enabled":             true,
	"agents.checkpoints.keep":                true,
	"agents.checkpoints.max_untracked_mb":    true,
	"agents.presets.NAME":                    true,
	"notify.enabled":                         true,
	"notify.web_url":                         true,
	"notify.content":                         true,
	"notify.quiet_active_seconds":            true,
	"notify.cooldown_seconds":                true,
	"notify.max_per_hour":                    true,
	"notify.allow_http_redirects":            true,
	"notify.triggers.approval":               true,
	"notify.triggers.plan":                   true,
	"notify.triggers.question":               true,
	"notify.triggers.ask":                    true,
	"notify.triggers.mail":                   true,
	"notify.triggers.errored":                true,
	"notify.triggers.finished":               true,
	"notify.webpush.subject":                 true,
	"notify.webpush.allow_insecure":          true,
	"dock.custom.NAME.command":               true,
	"dock.custom.NAME.refresh":               true,
	"dock.custom.NAME.on-click":              true,
	"dock.custom.NAME.max-width":             true,
	"dock.custom.NAME.fg":                    true,
	"dock.custom.NAME.bg":                    true,
	"dock.custom.NAME.bold":                  true,
	"dock.custom.NAME.cap_left":              true,
	"dock.custom.NAME.cap_right":             true,
	"dock.session":                           true,
	"dock.tabs.style":                        true,
	"dock.tabs.separator":                    true,
	"dock.tabs.separator_fg":                 true,
	"dock.tabs.active_fg":                    true,
	"dock.tabs.active_bg":                    true,
	"dock.tabs.active_bold":                  true,
	"dock.tabs.active_underline":             true,
	"dock.tabs.inactive_fg":                  true,
	"dock.tabs.inactive_bg":                  true,
	"dock.tabs.inactive_bold":                true,
	"dock.tabs.caps":                         true,
	"dock.tabs.number_glyphs":                true,
	"dock.tabs.zoom_marker":                  true,
	"dock.tabs.show_add":                     true,
	"dock.tabs.attention_fg":                 true,
	"dock.tabs.attention_bg":                 true,
	"dock.tabs.working_fg":                   true,
	"dock.tabs.working_bg":                   true,
	"dock.tabs.done_fg":                      true,
	"dock.tabs.done_bg":                      true,
	"dock.tabs.bell_marker":                  true,
	"dock.tabs.activity_marker":              true,
	"appearance.sidebar.custom.title":        true,
	"appearance.sidebar.custom.command":      true,
	"appearance.sidebar.custom.refresh":      true,
	"appearance.sidebar.pane.title":          true,
	"appearance.sidebar.pane.command":        true,
	"appearance.sidebar.pane.height":         true,
	"appearance.sidebar.left":                true,
	"appearance.sidebar.right":               true,
	"appearance.scroll_column_presets":       true,
	"notifications.agent.sounds.done":        true,
	"notifications.agent.sounds.needs_input": true,
	"hints.patterns":                         true,
	"links.rules":                            true,
	"files.open":                             true,
	"files.remote.allow_hosts":               true,
	"files.remote.deny_hosts":                true,
	"files.remote.open_types":                true,
	"files.remote.open_programs":             true,
	"quick_look.previewer":                   true,
	"tasks.stages":                           true,
	"ssh.handshake_timeout":                  true,
	"ssh.idle_timeout":                       true,
	"ssh.max_handshakes":                     true,
	"ssh.max_sessions":                       true,
	"menus.NAME":                             true,
	"plugins.enabled":                        true,
	"plugins.dirs":                           true,
}
