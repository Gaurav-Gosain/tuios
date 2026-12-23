package app

import (
	"strconv"
	"strings"
	"sync"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

type settingsRow struct {
	path string
	item *settingItem
}

//go:noinline
func optRows(paths string) []settingsRow {
	fields := strings.Fields(paths)
	out := make([]settingsRow, len(fields))
	for i, p := range fields {
		out[i] = settingsRow{path: p}
	}
	return out
}

func opt(path string) settingsRow { return settingsRow{path: path} }

func custom(covers string, item settingItem) settingsRow {
	item.Path = covers
	return settingsRow{item: &item}
}

var (
	settingLabelsOnce sync.Once
	settingLabelsMap  map[string]string
)

func settingLabels() map[string]string {
	settingLabelsOnce.Do(func() {
		const spec = "style.preset\tStyle\n" +
			"style.border\tPanel edge\n" +
			"style.selection\tSelected row\n" +
			"style.separators\tGroup lines\n" +
			"style.padding\tPanel padding\n" +
			"style.keys\tHint keys\n" +
			"style.title\tPanel title\n" +
			"daemon.trp_max_sessions\tTRP sessions per key\n" +
			"daemon.trp_max_verbs\tTRP verbs per key\n" +
			"daemon.trp_max_daemon_conns\tTRP daemon connections per key\n" +
			"daemon.trp_max_attaches\tTRP attaches per key\n" +
			"daemon.trp_attach_memory_mb\tTRP attach memory per key\n" +
			"daemon.trp_hold_minutes\tTRP session hold\n" +
			"recording.fps\tFrames a second\n" +
			"recording.directory\tRecording folder\n" +
			"recording.frames\tPNG frames\n" +
			"recording.badge\tRecording badge\n" +
			"agents.enabled\tAgent features\n" +
			"agents.fold_working\tFold Working\n" +
			"agents.answer_advance\tNext after an answer\n" +
			"agents.view_list\tAgent list\n" +
			"agents.mermaid\tMermaid diagrams\n" +
			"agents.acp_version\tACP version\n" +
			"agents.name_hint\tAgents name their panes\n" +
			"agents.reply_markers\tReply markers\n" +
			"agents.list_width\tAgent list width\n" +
			"agents.card_preview\tTask card preview\n" +
			"agents.card_preview_width\tTask card preview width\n" +
			"agents.reply_rows\tReply rows\n" +
			"agents.max_depth\tDeepest started pane\n" +
			"tasks.auto_stage\tMove task cards\n" +
			"tasks.machine_cap\tAgents before Any machine looks elsewhere\n" +
			"tasks.attachment_max_mib\tLargest file on a card (MiB)\n" +
			"tasks.attachments_per_card\tAttachments on one card\n" +
			"tasks.attachment_session_mib\tCard files in one session (MiB)\n" +
			"appearance.sidebar.editor\tFile editor\n" +
			"appearance.dock_workspace_label_max\tWorkspace label cap\n" +
			"appearance.dock_mode_icon_window\tWindow mode icon\n" +
			"appearance.dock_mode_icon_terminal\tTerminal mode icon\n" +
			"appearance.dock_mode_icon_tiling\tTiling mode icon\n" +
			"appearance.dockbar_position\tDock position\n" +
			"appearance.glyphs\tGlyph set\n" +
			"appearance.frame_panels\tFrame panels\n" +
			"appearance.pane_overlays\tOverlays like panes\n" +
			"appearance.theme_light\tLight theme\n" +
			"appearance.sidebar.row_style\tCurrent row\n" +
			"appearance.sidebar.header_style\tSection headers\n" +
			"appearance.sidebar.density\tSection spacing\n" +
			"appearance.window_title_style\tTitle style\n" +
			"appearance.window_title_align\tTitle place\n" +
			"appearance.border_focused_gradient\tFocused border gradient\n" +
			"appearance.border_gradient_angle\tGradient angle\n" +
			"appearance.hide_clock\tClock in the badge\n" +
			"appearance.hide_scrollbar\tScrollbar\n" +
			"appearance.time_marks\tTime marks\n" +
			"appearance.hide_window_buttons\tWindow buttons\n" +
			"appearance.scrollbar.style\tScrollbar style\n" +
			"appearance.show_clock\tClock\n" +
			"appearance.show_cpu\tCPU meter\n" +
			"appearance.show_ram\tRAM meter\n" +
			"appearance.sidebar.enabled\tSidebar\n" +
			"appearance.sidebar.per_session\tSidebar per session\n" +
			"spotlight.shake\tShake to toggle\n" +
			"appearance.sidebar.position\tPosition\n" +
			"appearance.sidebar.width\tWidth\n" +
			"appearance.window_title_position\tWindow title\n" +
			"appearance.whichkey_enabled\tWhich-key\n" +
			"appearance.whichkey_position\tWhich-key position\n" +
			"appearance.whichkey_delay_ms\tWhich-key delay\n" +
			"appearance.tooltip_delay_ms\tTooltip delay\n" +
			"appearance.zen_reveal_ms\tZen reveal delay\n" +
			"appearance.paste_preview_ms\tPaste card time\n" +
			"appearance.chord_timeout_ms\tChord timeout\n" +
			"appearance.wrap_lists\tWrap lists at the ends\n" +
			"appearance.gap\tPane gap\n" +
			"appearance.drop_preview\tDrop preview\n" +
			"appearance.drop_preview_delay\tDrop preview delay\n" +
			"appearance.niri_reverse_scroll\tReverse scroll\n" +
			"appearance.niri_scroll_cells\tStrip scroll step\n" +
			"mouse.double_click_ms\tDouble click interval\n" +
			"mouse.drag_threshold\tDrag threshold\n" +
			"appearance.niri_scroll_snap\tStrip snap\n" +
			"appearance.scroll_column_max\tColumn width cap\n" +
			"appearance.niri_click_reveals\tClick reveals column\n" +
			"appearance.niri_hover_reveals\tHover reveals column\n" +
			"appearance.motion\tMotion\n" +
			"appearance.calm\tCalm mode\n" +
			"appearance.screen_reader\tScreen reader\n" +
			"appearance.modal_dim\tDim behind panels\n" +
			"appearance.popup_dim\tDim behind popups\n" +
			"appearance.confirm_close\tConfirm pane close\n" +
			"appearance.confirm_quit\tConfirm quit\n" +
			"appearance.session_colors\tSession colors\n" +
			"appearance.session_border\tSession border\n" +
			"appearance.session_agent_title\tAgent title for sessions\n" +
			"appearance.global_session\tGlobal session\n" +
			"appearance.git_dirty\tGit dirty counts\n" +
			"appearance.links\tLinks\n" +
			"appearance.link_click\tLink click\n" +
			"appearance.link_opener\tLink opener\n" +
			"appearance.link_forward\tForward far localhost links\n" +
			"appearance.link_forward_ask\tAsk before a link forward\n" +
			"appearance.port_detect\tOpen ports\n" +
			"appearance.right_click_opens_menu\tRight-click menu\n" +
			"appearance.new_window_inherit_cwd\tInherit directory\n" +
			"appearance.new_window_follow_ssh\tFollow ssh\n" +
			"appearance.kitty_placeholders\tKitty placeholders\n" +
			"appearance.image_symbols\tImages as text\n" +
			"appearance.dock_pill_caps\tPill caps\n" +
			"appearance.dock_mode_split_letter\tSplit letter\n" +
			"appearance.dock_mode_pill\tMode pill\n" +
			"appearance.window_mode_indicator\tWindow mode indicator\n" +
			"keybindings.window_mode\tWindow mode\n" +
			"appearance.dock_prefix_indicator\tPrefix indicator\n" +
			"appearance.dock_compact\tCompact dock\n" +
			"appearance.dock_workspace_tabs\tWorkspace tabs\n" +
			"appearance.dock_workspace_tooltip\tWorkspace name on hover\n" +
			"dock.clock.format\tDock clock format\n" +
			"debug.show_key_events\tShow keys\n" +
			"debug.show_key_count\tKeys kept\n" +
			"appearance.idle_fps\tIdle poll rate\n" +
			"appearance.multi_copy_dim\tMulti copy dim\n" +
			"appearance.copy_search_max_matches\tSearch match limit\n" +
			"notifications.rate_limit_ms\tNotification rate limit\n" +
			"notifications.bell_rate_limit_ms\tBell rate limit\n" +
			"tape.banner_ms\tTape banner time\n" +
			"tape.done_linger_ms\tTape DONE time\n" +
			"appearance.sidebar.marquee_pause_ms\tMarquee pause\n" +
			"appearance.sidebar.marquee_step_ms\tMarquee step\n" +
			"dock.meter_interval_ms\tMeter interval\n" +
			"appearance.sidebar.git_refresh_ms\tGit refresh\n" +
			"daemon.log_level\tLog level\n" +
			"daemon.window_size\tSession size\n" +
			"tape.auto_review\tAuto-open review\n" +
			"tape.show_status\tShow tape status\n" +
			"hints.builtins\tHint patterns\n" +
			"hints.alphabet\tHint letters\n" +
			"panes.label_keys\tPane label keys\n" +
			"panes.navigator_layout\tNavigator layout\n" +
			"path_picker.show_hidden\tPath picker hidden files\n" +
			"hints.open\tCtrl opens a hint\n" +
			"hints.dim\tDim around hints\n" +
			"hints.all_panes\tHints on all panes\n" +
			"scratch.width\tScratch width\n" +
			"pip.width\tPicture-in-picture width\n" +
			"pip.height\tPicture-in-picture height\n" +
			"pip.corner\tPicture-in-picture corner\n" +
			"scratch.height\tScratch height\n" +
			"launcher.gui_command\tLauncher GUI command\n" +
			"launcher.keep_open\tKeep launched panes open\n" +
			"workspaces.return_when_empty\tGo back from an empty workspace\n" +
			"shell.integration\tShell integration\n" +
			"shell.login\tLogin shell\n" +
			"workspaces.new_window_when_empty\tOpen a pane on an empty workspace\n" +
			"worktree.path\tWorktree folder\n" +
			"worktree.setup\tWorktree setup command\n" +
			"worktree.setup_async\tStart the agent during setup\n" +
			"review.focus\tReview opens on\n" +
			"review.scope\tReview shows\n" +
			"paste_buffers.limit\tPaste buffers to keep\n" +
			"paste_buffers.max_kb\tPaste buffer size limit\n" +
			"appearance.sidebar.sections\tSections\n" +
			"appearance.sidebar.file_icons\tFile icons\n" +
			"appearance.sidebar.file_icon_colors\tFile icon colors\n" +
			"appearance.sidebar.files_git_status\tGit marks on files\n" +
			"appearance.sidebar.folder_click\tClick a folder\n" +
			"appearance.sidebar.file_drag\tDrag a file into a pane\n" +
			"appearance.sidebar.files_style\tFiles style\n" +
			"appearance.sidebar.file_actions\tFile actions\n" +
			"appearance.sidebar.group_main\tSeparate repository row\n" +
			"appearance.sidebar.file_delete\tDelete sends to\n" +
			"files.open_copy_ask_mb\tAsk before a far copy above (MiB)\n" +
			"files.open_copy_max_mb\tLargest far copy (MiB)\n" +
			"files.open_copy_keep_days\tKeep far copies (days)\n" +
			"files.remote.enabled\tFiles of other machines\n" +
			"files.remote.preview\tPreview a far path\n" +
			"files.remote.menu\tFar rows on the path menu\n" +
			"files.remote.open_system\tOpen a far file here\n" +
			"files.remote.read_only\tFar copies are read-only\n" +
			"files.remote.copy_here\tCopy a far file here\n" +
			"files.remote.preview_ask_mb\tAsk before a far preview above (MiB)\n" +
			"files.remote.cache_mb\tFar copy cache size (MiB)\n" +
			"appearance.sidebar.agent_rest_fold\tFold agents at rest after\n" +
			"appearance.sidebar.done_hold\tKeep the done mark for\n" +
			"appearance.sidebar.subagent_rows\tShow subagents as\n" +
			"appearance.sidebar.subagent_collapse\tSubagent heading\n" +
			"appearance.sidebar.subagent_fields\tSubagent fields\n" +
			"appearance.sidebar.subagent_max_rows\tSubagent row limit\n" +
			"appearance.sidebar.subagent_hide_finished\tHide finished subagents after\n" +
			"appearance.dock_workspace_tab_format\tWorkspace tab format\n" +
			"appearance.zoom_size\tZoom size\n" +
			"appearance.zoom_peek_columns\tZoom peek columns\n" +
			"appearance.animation_speed\tAnimation speed\n" +
			"appearance.theme_transition\tTheme transition\n" +
			"appearance.theme_transition_duration\tTheme transition time (ms)\n" +
			"motion.workspace\tWorkspace switch\n" +
			"motion.workspace_ms\tWorkspace switch time (ms)\n" +
			"motion.layout\tPane moves\n" +
			"motion.layout_ms\tPane move time (ms)\n" +
			"motion.zoom\tZoom\n" +
			"motion.zoom_ms\tZoom time (ms)\n" +
			"motion.overlays\tOverlay fade\n" +
			"motion.overlays_ms\tOverlay fade time (ms)\n" +
			"motion.sidebar\tSidebar shimmer\n" +
			"motion.scroll\tScrolling layout\n" +
			"motion.scroll_ms\tScrolling layout time (ms)\n" +
			"motion.copy\tCopy sweep motion\n" +
			"motion.confetti\tConfetti\n" +
			"appearance.zoom_borderless\tBorderless zoom\n" +
			"appearance.zoom_follows_focus\tZoom follows focus\n" +
			"appearance.window_button_zoom\tTiled zoom button\n" +
			"appearance.zoom_max_width\tZoom width\n" +
			"appearance.alt_drag\tAlt-drag to move\n" +
			"appearance.focus_wrap\tFocus wraps at the edge\n" +
			"appearance.auto_enter_terminal_on_focus\tType in a pane when focus moves to it\n" +
			"appearance.focus_follows_mouse_pause\tKey that pauses focus follows mouse\n" +
			"startup.tiled\tStart tiled\n" +
			"startup.daemon\tDaemon by default\n" +
			"startup.release_notes\tRelease notes after an update\n" +
			"startup.session\tStart session\n" +
			"startup.window\tStart pane\n" +
			"notifications.duration\tInfo duration\n" +
			"notifications.warning_duration\tWarning duration\n" +
			"notifications.error_duration\tError duration\n" +
			"notifications.error_sticky\tErrors wait for esc\n" +
			"notifications.bell\tPane bell\n" +
			"notifications.style\tMessage style\n" +
			"notifications.level\tMessages shown\n" +
			"notifications.log_hidden\tLog hidden messages\n" +
			"notifications.machine_offer\tOffer to add machines\n" +
			"notifications.agent.enabled\tAgent alerts\n" +
			"notifications.agent.notify\tAgent alert on the desktop\n" +
			"notifications.agent.dock\tAgent alert in the dock\n" +
			"notifications.agent.sound\tAgent alert sound\n" +
			"notifications.agent.sound_mode\tHow an alert sounds\n" +
			"notifications.agent.sound_cooldown_seconds\tGap between sounds\n" +
			"notifications.agent.settle_seconds\tWait before alerting\n" +
			"notifications.agent.suppress_focused\tSkip the pane you are in\n" +
			"notifications.agent.quiet_hours\tAgent quiet hours\n" +
			"notifications.agent.command\tAgent alert command\n" +
			"notifications.agent.states.working\tAlert when it starts work\n" +
			"notifications.agent.states.idle\tAlert when it goes quiet\n" +
			"notifications.agent.states.done\tAlert when it finishes\n" +
			"notifications.agent.states.needs_input\tAlert when it waits for you\n" +
			"notifications.agent.states.errored\tAlert when it fails\n" +
			"notifications.mail.between_agents\tMail between agents alerts"
		out := make(map[string]string, strings.Count(spec, "\n")+1)
		s := spec
		for s != "" {
			var line string
			if i := strings.IndexByte(s, '\n'); i >= 0 {
				line, s = s[:i], s[i+1:]
			} else {
				line, s = s, ""
			}
			if k, v, ok := strings.Cut(line, "\t"); ok {
				out[k] = v
			}
		}
		settingLabelsMap = out
	})
	return settingLabelsMap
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
	if label, ok := settingLabels()[path]; ok {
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
