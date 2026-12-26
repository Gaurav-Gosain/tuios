package app

import (
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

type settingsRow struct {
	path string
	item *settingItem
}

func opt(path string) settingsRow { return settingsRow{path: path} }

func custom(covers string, item settingItem) settingsRow {
	item.Path = covers
	return settingsRow{item: &item}
}

var settingLabels = map[string]string{
	"style.preset":                        "Style",
	"style.border":                        "Panel edge",
	"style.selection":                     "Selected row",
	"style.separators":                    "Group lines",
	"style.padding":                       "Panel padding",
	"style.keys":                          "Hint keys",
	"style.title":                         "Panel title",
	"daemon.trp_max_sessions":             "TRP sessions per key",
	"daemon.trp_max_verbs":                "TRP verbs per key",
	"daemon.trp_max_daemon_conns":         "TRP daemon connections per key",
	"daemon.trp_max_attaches":             "TRP attaches per key",
	"daemon.trp_attach_memory_mb":         "TRP attach memory per key",
	"daemon.trp_hold_minutes":             "TRP session hold",
	"recording.fps":                       "Frames a second",
	"recording.directory":                 "Recording folder",
	"recording.frames":                    "PNG frames",
	"recording.badge":                     "Recording badge",
	"agents.enabled":                      "Agent features",
	"agents.fold_working":                 "Fold Working",
	"agents.answer_advance":               "Next after an answer",
	"agents.view_list":                    "Agent list",
	"agents.mermaid":                      "Mermaid diagrams",
	"agents.acp_version":                  "ACP version",
	"agents.name_hint":                    "Agents name their panes",
	"agents.reply_markers":                "Reply markers",
	"agents.list_width":                   "Agent list width",
	"agents.card_preview":                 "Task card preview",
	"agents.card_preview_width":           "Task card preview width",
	"agents.reply_rows":                   "Reply rows",
	"agents.max_depth":                    "Deepest started pane",
	"tasks.auto_stage":                    "Move task cards",
	"tasks.machine_cap":                   "Agents before Any machine looks elsewhere",
	"tasks.attachment_max_mib":            "Largest file on a card (MiB)",
	"tasks.attachments_per_card":          "Attachments on one card",
	"tasks.attachment_session_mib":        "Card files in one session (MiB)",
	"appearance.sidebar.editor":           "File editor",
	"appearance.dock_workspace_label_max": "Workspace label cap",
	"appearance.dock_mode_icon_window":    "Window mode icon",
	"appearance.dock_mode_icon_terminal":  "Terminal mode icon",
	"appearance.dock_mode_icon_tiling":    "Tiling mode icon",
	"appearance.dockbar_position":         "Dock position",
	"appearance.glyphs":                   "Glyph set",
	"appearance.frame_panels":             "Frame panels",
	"appearance.pane_overlays":            "Overlays like panes",
	"appearance.theme_light":              "Light theme",
	"appearance.sidebar.row_style":        "Current row",
	"appearance.sidebar.header_style":     "Section headers",
	"appearance.sidebar.density":          "Section spacing",
	"appearance.window_title_style":       "Title style",
	"appearance.window_title_align":       "Title place",
	"appearance.border_focused_gradient":  "Focused border gradient",
	"appearance.border_gradient_angle":    "Gradient angle",
	"appearance.hide_clock":               "Clock in the badge",
	"appearance.hide_scrollbar":           "Scrollbar",
	"appearance.time_marks":               "Time marks",
	"appearance.hide_window_buttons":      "Window buttons",
	"appearance.scrollbar.style":          "Scrollbar style",
	"appearance.show_clock":               "Clock",
	"appearance.show_cpu":                 "CPU meter",
	"appearance.show_ram":                 "RAM meter",
	"appearance.sidebar.enabled":          "Sidebar",
	"appearance.sidebar.per_session":      "Sidebar per session",
	"spotlight.shake":                     "Shake to toggle",
	"appearance.sidebar.position":         "Position",
	"appearance.sidebar.width":            "Width",
	"appearance.window_title_position":    "Window title",
	"appearance.whichkey_enabled":         "Which-key",
	"appearance.whichkey_position":        "Which-key position",
	"appearance.whichkey_delay_ms":        "Which-key delay",
	"appearance.tooltip_delay_ms":         "Tooltip delay",
	"appearance.zen_reveal_ms":            "Zen reveal delay",
	"appearance.paste_preview_ms":         "Paste card time",
	"appearance.chord_timeout_ms":         "Chord timeout",
	"appearance.wrap_lists":               "Wrap lists at the ends",
	"appearance.gap":                      "Pane gap",
	"appearance.drop_preview":             "Drop preview",
	"appearance.drop_preview_delay":       "Drop preview delay",
	"appearance.niri_reverse_scroll":      "Reverse scroll",
	"appearance.niri_scroll_cells":        "Strip scroll step",
	"mouse.double_click_ms":               "Double click interval",
	"mouse.drag_threshold":                "Drag threshold",
	"appearance.niri_scroll_snap":         "Strip snap",
	"appearance.scroll_column_max":        "Column width cap",
	"appearance.niri_click_reveals":       "Click reveals column",
	"appearance.niri_hover_reveals":       "Hover reveals column",
	"appearance.motion":                   "Motion",
	"appearance.calm":                     "Calm mode",
	"appearance.screen_reader":            "Screen reader",
	"appearance.modal_dim":                "Dim behind panels",
	"appearance.popup_dim":                "Dim behind popups",
	"appearance.confirm_close":            "Confirm pane close",
	"appearance.confirm_quit":             "Confirm quit",
	"appearance.session_colors":           "Session colors",
	"appearance.session_border":           "Session border",
	"appearance.session_agent_title":      "Agent title for sessions",
	"appearance.global_session":           "Global session",
	"appearance.git_dirty":                "Git dirty counts",
	"appearance.links":                    "Links",
	"appearance.link_click":               "Link click",
	"appearance.link_opener":              "Link opener",
	"appearance.link_forward":             "Forward far localhost links",
	"appearance.link_forward_ask":         "Ask before a link forward",
	"appearance.port_detect":              "Open ports",
	"appearance.right_click_opens_menu":   "Right-click menu",
	"appearance.new_window_inherit_cwd":   "Inherit directory",
	"appearance.new_window_follow_ssh":    "Follow ssh",
	"appearance.kitty_placeholders":       "Kitty placeholders",
	"appearance.image_symbols":            "Images as text",
	"appearance.dock_pill_caps":           "Pill caps",
	"appearance.dock_mode_split_letter":   "Split letter",
	"appearance.dock_mode_pill":           "Mode pill",
	"appearance.window_mode_indicator":    "Window mode indicator",
	"keybindings.window_mode":             "Window mode",
	"appearance.dock_prefix_indicator":    "Prefix indicator",
	"appearance.dock_compact":             "Compact dock",
	"appearance.dock_workspace_tabs":      "Workspace tabs",
	"appearance.dock_workspace_tooltip":   "Workspace name on hover",
	"dock.clock.format":                   "Dock clock format",
	"debug.show_key_events":               "Show keys",
	"debug.show_key_count":                "Keys kept",
	"appearance.idle_fps":                 "Idle poll rate",
	"appearance.multi_copy_dim":           "Multi copy dim",
	"appearance.copy_search_max_matches":  "Search match limit",
	"notifications.rate_limit_ms":         "Notification rate limit",
	"notifications.bell_rate_limit_ms":    "Bell rate limit",
	"tape.banner_ms":                      "Tape banner time",
	"tape.done_linger_ms":                 "Tape DONE time",
	"appearance.sidebar.marquee_pause_ms": "Marquee pause",
	"appearance.sidebar.marquee_step_ms":  "Marquee step",
	"dock.meter_interval_ms":              "Meter interval",
	"appearance.sidebar.git_refresh_ms":   "Git refresh",
	"daemon.log_level":                    "Log level",
	"daemon.window_size":                  "Session size",
	"tape.auto_review":                    "Auto-open review",
	"tape.show_status":                    "Show tape status",
	"hints.builtins":                      "Hint patterns",
	"hints.alphabet":                      "Hint letters",
	"panes.label_keys":                    "Pane label keys",
	"panes.navigator_layout":              "Navigator layout",
	"path_picker.show_hidden":             "Path picker hidden files",
	"hints.open":                          "Ctrl opens a hint",
	"hints.dim":                           "Dim around hints",
	"hints.all_panes":                     "Hints on all panes",
	"scratch.width":                       "Scratch width",
	"pip.width":                           "Picture-in-picture width",
	"pip.height":                          "Picture-in-picture height",
	"pip.corner":                          "Picture-in-picture corner",
	"scratch.height":                      "Scratch height",
	"launcher.gui_command":                "Launcher GUI command",
	"launcher.keep_open":                  "Keep launched panes open",
	"workspaces.return_when_empty":        "Go back from an empty workspace",
	"shell.integration":                   "Shell integration",
	"shell.login":                         "Login shell",
	"workspaces.new_window_when_empty":    "Open a pane on an empty workspace",
	"worktree.path":                       "Worktree folder",
	"worktree.setup":                      "Worktree setup command",
	"worktree.setup_async":                "Start the agent during setup",
	"review.focus":                        "Review opens on",
	"review.scope":                        "Review shows",
	"paste_buffers.limit":                 "Paste buffers to keep",
	"paste_buffers.max_kb":                "Paste buffer size limit",

	"appearance.sidebar.sections":               "Sections",
	"appearance.sidebar.file_icons":             "File icons",
	"appearance.sidebar.file_icon_colors":       "File icon colors",
	"appearance.sidebar.files_git_status":       "Git marks on files",
	"appearance.sidebar.folder_click":           "Click a folder",
	"appearance.sidebar.file_drag":              "Drag a file into a pane",
	"appearance.sidebar.files_style":            "Files style",
	"appearance.sidebar.file_actions":           "File actions",
	"appearance.sidebar.group_main":             "Separate repository row",
	"appearance.sidebar.file_delete":            "Delete sends to",
	"files.open_copy_ask_mb":                    "Ask before a far copy above (MiB)",
	"files.open_copy_max_mb":                    "Largest far copy (MiB)",
	"files.open_copy_keep_days":                 "Keep far copies (days)",
	"files.remote.enabled":                      "Files of other machines",
	"files.remote.preview":                      "Preview a far path",
	"files.remote.menu":                         "Far rows on the path menu",
	"files.remote.open_system":                  "Open a far file here",
	"files.remote.read_only":                    "Far copies are read-only",
	"files.remote.copy_here":                    "Copy a far file here",
	"files.remote.preview_ask_mb":               "Ask before a far preview above (MiB)",
	"files.remote.cache_mb":                     "Far copy cache size (MiB)",
	"appearance.sidebar.agent_rest_fold":        "Fold agents at rest after",
	"appearance.sidebar.done_hold":              "Keep the done mark for",
	"appearance.sidebar.subagent_rows":          "Show subagents as",
	"appearance.sidebar.subagent_collapse":      "Subagent heading",
	"appearance.sidebar.subagent_fields":        "Subagent fields",
	"appearance.sidebar.subagent_max_rows":      "Subagent row limit",
	"appearance.sidebar.subagent_hide_finished": "Hide finished subagents after",
	"appearance.dock_workspace_tab_format":      "Workspace tab format",
	"appearance.zoom_size":                      "Zoom size",
	"appearance.zoom_peek_columns":              "Zoom peek columns",
	"appearance.animation_speed":                "Animation speed",
	"appearance.theme_transition":               "Theme transition",
	"appearance.theme_transition_duration":      "Theme transition time (ms)",
	"motion.workspace":                          "Workspace switch",
	"motion.workspace_ms":                       "Workspace switch time (ms)",
	"motion.layout":                             "Pane moves",
	"motion.layout_ms":                          "Pane move time (ms)",
	"motion.zoom":                               "Zoom",
	"motion.zoom_ms":                            "Zoom time (ms)",
	"motion.overlays":                           "Overlay fade",
	"motion.overlays_ms":                        "Overlay fade time (ms)",
	"motion.sidebar":                            "Sidebar shimmer",
	"motion.scroll":                             "Scrolling layout",
	"motion.scroll_ms":                          "Scrolling layout time (ms)",
	"motion.copy":                               "Copy sweep motion",
	"motion.confetti":                           "Confetti",
	"appearance.zoom_borderless":                "Borderless zoom",
	"appearance.zoom_follows_focus":             "Zoom follows focus",
	"appearance.scroll_zoom_follows_focus":      "Zoom follows focus in scrolling columns",
	"appearance.window_button_zoom":             "Tiled zoom button",
	"appearance.zoom_max_width":                 "Zoom width",
	"appearance.alt_drag":                       "Alt-drag to move",
	"appearance.focus_wrap":                     "Focus wraps at the edge",
	"appearance.auto_enter_terminal_on_focus":   "Type in a pane when focus moves to it",
	"appearance.focus_follows_mouse_pause":      "Key that pauses focus follows mouse",
	"startup.tiled":                             "Start tiled",
	"startup.daemon":                            "Daemon by default",
	"startup.release_notes":                     "Release notes after an update",
	"startup.session":                           "Start session",
	"startup.window":                            "Start pane",

	"notifications.duration":                     "Info duration",
	"notifications.warning_duration":             "Warning duration",
	"notifications.error_duration":               "Error duration",
	"notifications.error_sticky":                 "Errors wait for esc",
	"notifications.bell":                         "Pane bell",
	"notifications.style":                        "Message style",
	"notifications.level":                        "Messages shown",
	"notifications.log_hidden":                   "Log hidden messages",
	"notifications.machine_offer":                "Offer to add machines",
	"notifications.agent.enabled":                "Agent alerts",
	"notifications.agent.notify":                 "Agent alert on the desktop",
	"notifications.agent.dock":                   "Agent alert in the dock",
	"notifications.agent.sound":                  "Agent alert sound",
	"notifications.agent.sound_mode":             "How an alert sounds",
	"notifications.agent.sound_cooldown_seconds": "Gap between sounds",
	"notifications.agent.settle_seconds":         "Wait before alerting",
	"notifications.agent.suppress_focused":       "Skip the pane you are in",
	"notifications.agent.quiet_hours":            "Agent quiet hours",
	"notifications.agent.command":                "Agent alert command",
	"notifications.agent.states.working":         "Alert when it starts work",
	"notifications.agent.states.idle":            "Alert when it goes quiet",
	"notifications.agent.states.done":            "Alert when it finishes",
	"notifications.agent.states.needs_input":     "Alert when it waits for you",
	"notifications.agent.states.errored":         "Alert when it fails",
	"notifications.mail.between_agents":          "Mail between agents alerts",
}

var settingInverted = map[string]bool{
	"appearance.hide_window_buttons": true,
	"appearance.hide_scrollbar":      true,
	"appearance.hide_clock":          true,
}

var settingPlaceholders = map[string]string{
	"appearance.sidebar.editor":            "micro, nano, or vim -f",
	"appearance.window_title_format":       "{index}: {title}",
	"appearance.host_title":                "{title} · {session}",
	"appearance.dock_workspace_tab_format": "{index}: {name}",
	"appearance.sidebar.sections":          "sessions:25,terminals,files:25,agents:34",
	"appearance.clock_format":              "Mon 3:04PM",
	"dock.clock.format":                    "15:04",
	"appearance.preferred_shell":           "/bin/bash",
	"appearance.word_characters":           "@-./_~?&=%+#",
	"hints.builtins":                       "url,path,sha,ip",
	"notifications.agent.command":          "notify-send {state} {title}",
	"notifications.agent.quiet_hours":      "22:00-08:00",
}

var settingUnset = map[string]string{
	"appearance.sidebar.editor":            "($EDITOR / $VISUAL / vi)",
	"appearance.window_title_format":       "(raw title)",
	"appearance.host_title":                "(off)",
	"appearance.dock_workspace_tab_format": "(name only)",
	"appearance.preferred_shell":           "(auto-detect)",
	"appearance.clock_format":              config.DefaultClockFormat,
	"dock.clock.format":                    "(appearance.clock_format)",
	"appearance.dock_mode_icon_window":     "(no icon)",
	"appearance.dock_mode_icon_terminal":   "(no icon)",
	"appearance.dock_mode_icon_tiling":     "(no icon)",
}

var settingSteps = map[string]int{
	"appearance.scrollback_lines":          1000,
	"appearance.zoom_max_width":            10,
	"appearance.dim_unfocused":             5,
	"appearance.modal_dim":                 5,
	"appearance.popup_dim":                 5,
	"appearance.animation_speed":           25,
	"appearance.theme_transition_duration": 50,
	"motion.workspace_ms":                  50,
	"motion.layout_ms":                     50,
	"motion.zoom_ms":                       50,
	"motion.overlays_ms":                   20,
	"motion.scroll_ms":                     50,
	"hints.dim":                            5,
	"appearance.sidebar.width":             2,
}

func settingLabel(path string) string {
	if label, ok := settingLabels[path]; ok {
		return label
	}
	segment := path
	if i := strings.LastIndex(path, "."); i >= 0 {
		segment = path[i+1:]
	}
	words := strings.ReplaceAll(segment, "_", " ")
	if words == "" {
		return path
	}
	return strings.ToUpper(words[:1]) + words[1:]
}

func (m *OS) optionValue(path string) string {
	o, ok := config.LookupOption(path)
	if !ok {
		return ""
	}
	if m.UserConfig == nil {
		return o.Default
	}
	value, ok := config.GetOptionValue(m.UserConfig, path)
	if !ok {
		return o.Default
	}
	return value
}

func (m *OS) optionEffective(path string) string {
	o, ok := config.LookupOption(path)
	if !ok {
		return ""
	}
	value := m.optionValue(path)
	switch o.Type {
	case config.OptionString:
		if value == "" && len(o.Accepted) > 0 {
			if o.Default != "" {
				return o.Default
			}
			return o.Accepted[0]
		}
	case config.OptionInt:
		if value == "0" && o.Default != "0" {
			return o.Default
		}
	}
	return value
}

func (m *OS) optionInt(path string) int {
	n, err := strconv.Atoi(m.optionEffective(path))
	if err != nil {
		return 0
	}
	return n
}

func (m *OS) optionBool(path string) bool {
	return m.optionEffective(path) == "true"
}

func (m *OS) setOption(path, value string) {
	if m.UserConfig == nil {
		m.UserConfig = config.DefaultConfig()
		m.ConfigReadOnly = true
	}
	m.UserConfig.ReleaseOption(path)
	if err := m.setConfigFromRegistry(path, value); err != nil {
		m.ShowNotification(err.Error(), "error", m.Settings.NotificationDuration)
	}
}

func (m *OS) registryItem(path string) settingItem {
	o, ok := config.LookupOption(path)
	if !ok {
		return settingItem{Path: path, Label: path, Desc: "no registry entry at this path"}
	}

	item := settingItem{
		Path:    path,
		Label:   settingLabel(path),
		Desc:    o.Description,
		derived: true,
	}

	switch {
	case o.Color:
		coloured := colorSettingItem(path)
		coloured.Path = path
		coloured.derived = true
		return coloured

	case o.Type == config.OptionBool:
		invert := settingInverted[path]
		item.Control = controlBool
		item.boolVal = func(m *OS) bool { return m.optionBool(path) != invert }
		item.adjust = func(m *OS, _ int) {
			next := !(m.optionBool(path) != invert)
			m.setOption(path, strconv.FormatBool(next != invert))
		}

	case o.Type == config.OptionInt:
		lo, hi := o.Min, o.Max
		if hi <= 0 {
			hi = optionStepCeiling
		}
		step := 1
		if s, ok := settingSteps[path]; ok {
			step = s
		}
		item.Control = controlInt
		item.value = func(m *OS) string {
			return o.WithUnit(strconv.Itoa(m.optionInt(path)))
		}
		item.adjust = func(m *OS, dir int) {
			m.setOption(path, strconv.Itoa(clampInt(m.optionInt(path)+dir*step, lo, hi)))
		}
		item.setNum = func(m *OS, v int) {
			m.setOption(path, strconv.Itoa(clampInt(v, lo, hi)))
		}
		item.numMin, item.numMax = lo, hi
		if o.Percent {
			item.meter = func(m *OS) float64 {
				if hi <= lo {
					return 0
				}
				return float64(clampInt(m.optionInt(path), lo, hi)-lo) / float64(hi-lo)
			}
		}

	case len(o.Accepted) > 0:
		accepted := o.Accepted
		item.Control = controlEnum
		item.Options = accepted
		item.value = func(m *OS) string { return m.optionEffective(path) }
		item.adjust = func(m *OS, dir int) {
			m.setOption(path, cycleEnum(accepted, m.optionEffective(path), dir))
		}

	default:
		item.Control = controlString
		item.Placeholder = settingPlaceholders[path]
		item.Unset = settingUnset[path]
		if item.Unset == "" {
			item.Unset = "(default)"
		}
		if item.Placeholder != "" {
			item.Desc += ", e.g. " + item.Placeholder
		}
		item.value = func(m *OS) string { return m.optionValue(path) }
		item.setStr = func(m *OS, v string) { m.setOption(path, v) }
	}

	return item
}

const optionStepCeiling = 1000000

func (m *OS) resolveRows(rows []settingsRow) []settingItem {
	items := make([]settingItem, 0, len(rows))
	for _, row := range rows {
		if row.item != nil {
			items = append(items, *row.item)
			continue
		}
		items = append(items, m.registryItem(row.path))
	}
	return items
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

	"appearance.sidebar.show_windows": "moved into appearance.sidebar.sections. The Sections editor is the row",
	"appearance.sidebar.show_agents":  "moved into appearance.sidebar.sections. The Sections editor is the row",
	"appearance.hide_clock":           "the positive spelling appearance.show_clock has the row",

	"notifications.agent.command":       "a shell command the host runs. A panel that any client can open does not show it",
	"appearance.selection.copy_command": "a shell command the host runs on each yank. A panel that any client can open does not show it",

	"screenshot.directory": "a write path on the server. A panel that any client can open does not show it",
	"screenshot.font_file": "a read path on the server. A panel that any client can open does not show it",

	"appearance.welcome_logo": "multi-line ASCII art. A one-line text field cannot edit it; set it in the config file",
}
