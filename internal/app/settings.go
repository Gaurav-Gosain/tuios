package app

import (
	"image/color"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/plural"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
	"github.com/Gaurav-Gosain/tuios/internal/testknob"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

type settingControl int

const (
	controlEnum settingControl = iota
	controlBool
	controlInt
	controlString
	controlColor
	controlStatus
)

type settingItem struct {
	Path           string
	Label          string
	Aside          string
	Desc           string
	Control        settingControl
	Options        []string
	Placeholder    string
	Unset          string
	value          func(m *OS) string
	boolVal        func(m *OS) bool
	adjust         func(m *OS, dir int)
	setStr         func(m *OS, v string)
	swatch         func(ground color.Color, s *config.Settings) color.Color
	ink            func(pal *chromekit.Palette) color.Color
	activate       func(m *OS) tea.Cmd
	meter          func(m *OS) float64
	setNum         func(m *OS, v int)
	numMin, numMax int
	derived        bool
	differs        func(m *OS) bool
	reset          func(m *OS)
	resetShown     string
	undo           func(m *OS) func(m *OS)
	Covers         []string
}

type settingsCategory struct {
	Name  string
	Items []settingItem
}

func cycleEnum(options []string, current string, dir int) string {
	if len(options) == 0 {
		return current
	}
	idx := 0
	for i, o := range options {
		if o == current {
			idx = i
			break
		}
	}
	idx = (idx + dir + len(options)) % len(options)
	return options[idx]
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func (m *OS) applyAppearanceLive(retile bool) {
	m.followThemeChange()
	m.applyFrameRate()
	m.detectDisplayRate(false)
	m.adoptConfigPaneGeometry()
	m.refreshKittyPlaceholderMode()
	m.refreshImageSymbols()
	m.MarkAllDirty()
	if retile && m.AutoTiling {
		m.TileAllWindows()
	}
	m.SyncStateToDaemon()
}

func (m *OS) adoptConfigPaneGeometry() {
	if m.Settings.SharedBorders != m.lastConfigSharedBorders {
		m.lastConfigSharedBorders = m.Settings.SharedBorders
		m.SharedBorders = m.Settings.SharedBorders
	}
	if m.Settings.PaneGap != m.lastConfigPaneGap {
		m.lastConfigPaneGap = m.Settings.PaneGap
		m.PaneGap = m.Settings.PaneGap
	}
	if m.Settings.ScrollColumnWidth != m.lastConfigScrollWidth {
		m.lastConfigScrollWidth = m.Settings.ScrollColumnWidth
		m.ScrollColumnWidth = m.Settings.ScrollColumnWidth
	}
	m.adoptConfigMasterLayout()
}

// ApplyAppearanceLive is applyAppearanceLive for callers outside the package.
// The out-of-process fuzz target (internal/fuzz/apptarget) flips the same
// appearance globals the settings page does and has to land them the same way;
// open-coding the two calls there would be a copy that drifts the moment this
// one grows a third.
func (m *OS) ApplyAppearanceLive(retile bool) { m.applyAppearanceLive(retile) }

func (m *OS) applyTheme(name string) {
	if name == themeNone {
		_ = theme.Initialize(theme.NoneID)
	} else {
		_ = theme.Initialize(name)
	}
	m.UpdateAllWindowThemes()
}

func (m *OS) applyBorderColors() {
	var overrides theme.BorderOverrides
	if m.UserConfig != nil {
		overrides = m.UserConfig.Appearance.BorderOverrides()
	}
	theme.SetBorderOverrides(overrides)
	m.MarkAllDirty()
}

func (m *OS) applyChromeColors() {
	var roles map[string]string
	if m.UserConfig != nil {
		roles = m.UserConfig.Appearance.ChromeOverrides()
	}
	theme.SetChromeOverrides(roles)
	m.MarkAllDirty()
}

func (m *OS) persistSettings() tea.Cmd {
	if m.UserConfig == nil {
		return nil
	}
	m.keepsSwitchFrames()
	if m.ConfigReadOnly {
		cmd := m.applyAgentsSwitch()
		if !m.configReadOnlyTold && !m.LearnMode {
			m.configReadOnlyTold = true
			m.ShowNotification("Settings apply to this session only. The config file is not changed.", "warning", 0)
		}
		return cmd
	}
	write, err := config.RenderUserConfig(m.UserConfig)
	if err != nil {
		m.ShowNotification("Could not save settings: "+err.Error(), "error", 0)
		return nil
	}
	apply := m.applyHostsCmd()
	agents := m.applyAgentsSwitch()
	write = m.queueSettingsSave(write)
	hold := testknob.Millis("settings_save_hold_ms")
	save := func() tea.Msg {
		if hold > 0 {
			time.Sleep(hold)
		}
		note, err := write()
		if err != nil {
			return settingsSaveFailedMsg{err: err}
		}
		if !note.Empty() {
			said := func() tea.Msg { return settingsSaveRedirectedMsg{note: note} }
			if apply != nil {
				return tea.Batch(said, apply)()
			}
			return said()
		}
		if apply != nil {
			return apply()
		}
		return nil
	}
	if agents == nil {
		return save
	}
	return tea.Batch(agents, save)
}

type settingsSaveFailedMsg struct{ err error }

type settingsSaveRedirectedMsg struct{ note config.WriteNote }

func (m *OS) setAppearance(fn func(a *config.AppearanceConfig)) {
	if m.UserConfig != nil {
		fn(&m.UserConfig.Appearance)
	}
}

func (m *OS) setDebug(fn func(d *config.DebugConfig)) {
	if m.UserConfig != nil {
		fn(&m.UserConfig.Debug)
	}
}

// ToggleShowKeys flips the showkeys overlay, mirrors the new state into the
// persisted [debug] show_key_events config, and saves it. Shared by the settings
// toggle, the command-palette entry, and the keybinding so all of them stay in
// sync and survive a restart.
func (m *OS) ToggleShowKeys() tea.Cmd {
	m.ShowKeys = !m.ShowKeys
	m.setDebug(func(d *config.DebugConfig) { d.ShowKeyEvents = m.ShowKeys })
	return m.persistSettings()
}

// ToggleFocusFollowsMouse flips focus-follows-mouse, mirrors the new state into
// the persisted appearance config, and saves it. Shared by the settings row and
// the command-palette entry so both stay in sync and survive a restart.
func (m *OS) ToggleFocusFollowsMouse() tea.Cmd {
	m.Settings.FocusFollowsMouse = !m.Settings.FocusFollowsMouse
	m.setAppearance(func(a *config.AppearanceConfig) { a.FocusFollowsMouse = new(m.Settings.FocusFollowsMouse) })
	return m.persistSettings()
}

const themeNone = "none"

var fpsOptions = []string{fpsAutoLabel, "30", "60", "90", "120", "144", "165", "240"}

const fpsAutoLabel = "Auto"

func enumItem(label, desc string, options []string, get func() string, set func(m *OS, v string)) settingItem {
	return settingItem{
		Label:   label,
		Desc:    desc,
		Control: controlEnum,
		Options: options,
		value:   func(_ *OS) string { return get() },
		adjust: func(m *OS, dir int) {
			set(m, cycleEnum(options, get(), dir))
		},
	}
}

func boolItem(label, desc string, get func() bool, set func(m *OS, v bool)) settingItem {
	return settingItem{
		Label:   label,
		Desc:    desc,
		Control: controlBool,
		boolVal: func(_ *OS) bool { return get() },
		adjust:  func(m *OS, _ int) { set(m, !get()) },
	}
}

var (
	settingsAppearancePaths = []string{
		"agents.enabled",
		"@theme",
		"@themeEdit",
		"appearance.theme_light",
		"@glyph",
		"@shareLook",
		"appearance.border_style",
		"appearance.frame_panels",
		"appearance.pane_overlays",
		"appearance.overlay_border_color",
		"appearance.window_title_position",
		"appearance.window_title_style",
		"appearance.window_title_align",
		"appearance.window_title_format",
		"appearance.host_title",
		"@sharedBorders",
		"appearance.hide_window_buttons",
		"appearance.window_button_style",
		"appearance.window_button_position",
		"appearance.hide_scrollbar",
		"appearance.scrollbar.style",
		"appearance.scrollbar.tint",
		"appearance.scrollbar.thumb",
		"appearance.scrollbar.track",
		"appearance.time_marks",
		"appearance.border_focused_color",
		"appearance.border_focused_color_window",
		"appearance.border_focused_color_terminal",
		"appearance.border_unfocused_color",
		"appearance.border_focused_gradient",
		"appearance.border_gradient_angle",
		"appearance.chrome.accent",
		"appearance.chrome.accent_bright",
		"appearance.chrome.success",
		"appearance.chrome.warning",
		"appearance.chrome.error",
		"appearance.chrome.info",
		"appearance.chrome.surface",
		"appearance.chrome.canvas",
		"appearance.chrome.panel",
		"appearance.chrome.card",
		"@paneGap",
		"appearance.tiling_scheme",
		"appearance.drop_preview",
		"appearance.drop_preview_delay",
		"@masterRatio",
		"appearance.master_position",
		"appearance.master_count",
		"appearance.master_grid",
		"@scrollColumnWidth",
		"appearance.scroll_column_max",
		"appearance.dim_unfocused",
		"appearance.multi_copy_dim",
		"appearance.copy_search_max_matches",
		"appearance.dim_foreground",
		"appearance.dim_multifocus",
		"appearance.modal_dim",
		"appearance.popup_dim",
		"appearance.panel_padding",
		"appearance.zen_mode",
		"appearance.zen_reveal_ms",
		"appearance.links",
		"appearance.link_click",
		"appearance.link_hover",
		"appearance.link_label",
		"appearance.link_opener",
		"appearance.link_forward",
		"appearance.link_forward_ask",
		"appearance.port_detect",
		"appearance.session_colors",
		"appearance.session_border",
		"appearance.session_agent_title",
	}
	settingsBackgroundPaths = []string{
		"appearance.background",
		"appearance.pane_background",
		"appearance.desktop_background",
		"appearance.window_chrome_background",
		"appearance.dock_background",
		"appearance.sidebar.background",
	}
	settingsSidebarPaths = []string{
		"appearance.sidebar.enabled",
		"appearance.sidebar.per_session",
		"appearance.sidebar.position",
		"appearance.sidebar.width",
		"@sectionLayout",
		"appearance.sidebar.header_case",
		"appearance.sidebar.row_style",
		"appearance.sidebar.header_style",
		"appearance.sidebar.cursor_background",
		"appearance.sidebar.density",
		"appearance.sidebar.show_glyphs",
		"appearance.sidebar.show_counts",
		"appearance.sidebar.files_button",
		"appearance.sidebar.show_numbers",
		"appearance.sidebar.file_icons",
		"appearance.sidebar.file_icon_colors",
		"appearance.sidebar.files_git_status",
		"appearance.sidebar.folder_click",
		"appearance.sidebar.file_drag",
		"appearance.sidebar.files_style",
		"appearance.sidebar.editor",
		"appearance.sidebar.file_actions",
		"appearance.sidebar.file_delete",
		"files.open_copy_ask_mb",
		"files.open_copy_max_mb",
		"files.open_copy_keep_days",
		"files.remote.enabled",
		"files.remote.preview",
		"files.remote.menu",
		"files.remote.open_system",
		"files.remote.read_only",
		"files.remote.copy_here",
		"files.remote.preview_ask_mb",
		"files.remote.cache_mb",
		"files.drop_keep_hours",
		"files.drop_keep_mb",
		"appearance.sidebar.group_main",
		"appearance.sidebar.marquee",
		"appearance.sidebar.marquee_pause_ms",
		"appearance.sidebar.marquee_step_ms",
		"appearance.sidebar.peek",
		"appearance.sidebar.tooltips",
		"appearance.sidebar.git_refresh_ms",
		"appearance.git_dirty",
		"appearance.global_session",
	}
	settingsAgentSidebarPaths = []string{
		"appearance.sidebar.agent_rest_fold",
		"appearance.sidebar.done_hold",
		"appearance.sidebar.subagent_rows",
		"appearance.sidebar.subagent_collapse",
		"appearance.sidebar.subagent_fields",
		"appearance.sidebar.subagent_max_rows",
		"appearance.sidebar.subagent_hide_finished",
	}
	settingsSelectionPaths = []string{
		"appearance.selection.bg",
		"appearance.selection.fg",
		"appearance.selection.bold",
		"appearance.selection.search_bg",
		"appearance.selection.search_fg",
		"appearance.selection.match_bg",
		"appearance.selection.match_fg",
		"appearance.selection.cursor_bg",
		"appearance.selection.cursor_fg",
		"appearance.selection.flash",
		"appearance.selection.flash_ms",
		"appearance.selection.flash_style",
		"appearance.selection.flash_color",
		"appearance.selection.multi_format",
		"appearance.selection.copy_entry",
		"appearance.selection.osc52_write",
		"paste_buffers.limit",
		"paste_buffers.max_kb",
		"hints.builtins",
		"hints.alphabet",
		"hints.open",
		"hints.dim",
		"hints.all_panes",
		"panes.label_keys",
		"panes.navigator_layout",
		"panes.navigator_search",
		"panes.drag_and_drop",
		"panes.drag_and_drop_desktop",
		"path_picker.show_hidden",
	}
	settingsDockPaths = []string{
		"appearance.dockbar_position",
		"@dockComponents",
		"appearance.show_clock",
		"appearance.clock_format",
		"dock.clock.format",
		"appearance.show_cpu",
		"appearance.show_ram",
		"dock.meter_interval_ms",
		"appearance.dock_workspace_tabs",
		"appearance.dock_workspace_tab_format",
		"appearance.dock_workspace_tooltip",
		"appearance.tooltip_delay_ms",
		"appearance.dock_workspace_label_max",
		"appearance.dock_pill_caps",
		"appearance.dock_prefix_indicator",
		"appearance.dock_mode_icon_window",
		"appearance.dock_mode_icon_terminal",
		"appearance.dock_mode_icon_tiling",
		"appearance.dock_mode_pill",
		"appearance.window_mode_indicator",
		"appearance.dock_mode_split_letter",
		"appearance.dock_compact",
	}
	settingsBehaviorPaths = []string{
		"@profile",
		"@calm",
		"appearance.motion",
		"appearance.animation_speed",
		"appearance.theme_transition",
		"appearance.theme_transition_duration",
		"appearance.confirm_close",
		"appearance.confirm_quit",
		"appearance.whichkey_enabled",
		"appearance.whichkey_position",
		"appearance.whichkey_delay_ms",
		"appearance.wrap_lists",
		"appearance.focus_follows_mouse",
		"appearance.focus_follows_mouse_pause",
		"appearance.paste_preview",
		"appearance.paste_preview_ms",
		"keybindings.window_mode",
		"appearance.click_to_type",
		"appearance.auto_enter_terminal_on_focus",
		"appearance.nvim_navigation",
		"appearance.focus_wrap",
		"appearance.alt_drag",
		"appearance.right_click_opens_menu",
		"mouse.double_click_ms",
		"mouse.drag_threshold",
		"appearance.new_window_inherit_cwd",
		"appearance.new_window_follow_ssh",
		"appearance.niri_reverse_scroll",
		"appearance.niri_scroll_cells",
		"appearance.niri_scroll_snap",
		"appearance.niri_click_reveals",
		"appearance.niri_hover_reveals",
		"appearance.prefix_repeat_time",
		"appearance.chord_timeout_ms",
		"@maxFPS",
		"appearance.cell_frames",
		"appearance.idle_fps",
		"appearance.preferred_shell",
		"shell.integration",
		"shell.login",
		"agents.fold_working",
		"agents.answer_advance",
		"agents.view_list",
		"agents.mermaid",
		"agents.askpass",
		"agents.name_hint",
		"agents.reply_markers",
		"agents.acp_version",
		"agents.list_width",
		"agents.card_preview",
		"agents.card_preview_width",
		"agents.reply_rows",
		"agents.ask_wait_seconds",
		"agents.undo_window_seconds",
		"agents.max_depth",
		"review.focus",
		"review.scope",
		"pip.width",
		"pip.height",
		"pip.corner",
	}
	settingsAlertPaths = []string{
		"notifications.duration",
		"notifications.warning_duration",
		"notifications.error_duration",
		"notifications.error_sticky",
		"notifications.rate_limit_ms",
		"notifications.bell_rate_limit_ms",
		"notifications.bell",
		"notifications.style",
		"notifications.level",
		"notifications.log_hidden",
		"notifications.machine_offer",
	}
	settingsMotionNames = []string{
		"workspace", "workspace_ms", "layout", "layout_ms", "zoom", "zoom_ms", "overlays", "overlays_ms",
		"sidebar", "scroll", "scroll_ms", "copy", "confetti",
	}
	settingsStartupPaths = []string{
		"startup.open_default_window",
		"startup.tiled",
		"startup.layout",
		"startup.start_in_terminal_mode",
		"startup.release_notes",
		"startup.daemon",
		"startup.session",
		"startup.window",
	}
	settingsAdvancedPaths = []string{
		"appearance.scrollback_lines",
		"appearance.scrollback_keep_on_clear",
		"appearance.scroll_lines",
		"appearance.copy_on_select",
		"appearance.word_characters",
		"appearance.zoom_size",
		"appearance.zoom_peek_columns",
		"appearance.zoom_borderless",
		"appearance.zoom_follows_focus",
		"appearance.scroll_zoom_follows_focus",
		"appearance.window_button_zoom",
		"appearance.zoom_max_width",
		"appearance.kitty_placeholders",
		"appearance.image_symbols",
		"@showKeys",
		"debug.show_key_count",
	}
	settingsSpotlightPaths = []string{
		"@spotlight",
		"spotlight.follow",
		"spotlight.radius",
		"spotlight.dim",
		"spotlight.edge",
		"spotlight.shake",
	}
	settingsDaemonPaths = []string{
		"daemon.log_level",
		"daemon.window_size",
		"daemon.keep_awake",
		"awake.animation",
		"daemon.client_follows_upgrade",
		"daemon.persist_scrollback",
		"daemon.persist_scrollback_lines",
		"daemon.persist_scrollback_kb",
		"daemon.pane_log_dir",
		"daemon.pane_log_max_mb",
		"daemon.pane_log_keep",
		"daemon.cleanup_seconds",
		"daemon.pr_poll_seconds",
		"daemon.transfer_keep_seconds",
		"daemon.save_seconds",
		"daemon.exec_timeout_seconds",
		"daemon.reconnect_seconds",
		"daemon.host_heartbeat_seconds",
		"daemon.host_heartbeat_timeout_seconds",
		"daemon.host_call_timeout_seconds",
		"daemon.trp_max_sessions",
		"daemon.trp_max_verbs",
		"daemon.trp_max_daemon_conns",
		"daemon.trp_max_attaches",
		"daemon.trp_attach_memory_mb",
		"daemon.trp_hold_minutes",
		"rex.list",
		"rex.bridge",
		"rex.server",
		"scratch.width",
		"scratch.height",
		"launcher.gui_command",
		"launcher.keep_open",
		"workspaces.return_when_empty",
		"workspaces.new_window_when_empty",
		"worktree.path",
		"worktree.setup",
		"worktree.setup_async",
	}
	settingsDaemonAgentPaths = []string{
		"daemon.agent_autodetect",
		"daemon.agent_detect_seconds",
		"daemon.agent_stall_seconds",
		"daemon.subagent_fade_seconds",
		"daemon.dispatch_ready_seconds",
		"daemon.resume_agents",
		"daemon.resume_programs",
		"tasks.auto_stage",
		"tasks.machine_cap",
		"tasks.attachment_max_mib",
		"tasks.attachments_per_card",
		"tasks.attachment_session_mib",
	}
	settingsTapePaths = []string{
		"tape.autorun",
		"tape.auto_review",
		"tape.show_status",
		"tape.banner_ms",
		"tape.done_linger_ms",
	}
	settingsScreenshotPaths = []string{
		"screenshot.format",
		"screenshot.frame",
		"screenshot.background",
		"screenshot.controls",
		"screenshot.title_format",
		"screenshot.padding",
		"screenshot.radius",
		"screenshot.shadow",
		"screenshot.scale",
		"screenshot.font_family",
		"screenshot.cursor",
		"screenshot.copy",
		"screenshot.preview",
	}
	settingsRecordingPaths = []string{
		"recording.fps",
		"recording.directory",
		"recording.frames",
		"recording.badge",
	}
	settingsSaverPaths = []string{
		"screensaver.enabled",
		"screensaver.idle_minutes",
		"@screensaverEffect",
		"screensaver.while_busy",
	}
)

func (m *OS) settingRowsFromPaths(paths []string) []settingsRow {
	rows := make([]settingsRow, len(paths))
	for i, p := range paths {
		switch p {
		case "@theme":
			rows[i] = custom("appearance.theme", m.themeItem())
		case "@themeEdit":
			rows[i] = custom("", m.themeEditItem())
		case "@glyph":
			rows[i] = custom("appearance.glyphs", m.glyphItem())
		case "@shareLook":
			rows[i] = custom("", m.shareLookItem())
		case "@sharedBorders":
			rows[i] = custom("appearance.shared_borders", m.sharedBordersItem())
		case "@paneGap":
			rows[i] = custom("appearance.gap", m.paneGapItem())
		case "@masterRatio":
			rows[i] = custom("appearance.master_ratio", m.masterRatioItem())
		case "@scrollColumnWidth":
			rows[i] = custom("appearance.scroll_column_width", m.scrollColumnWidthItem())
		case "@sectionLayout":
			rows[i] = custom("appearance.sidebar.sections", m.sectionLayoutItem())
		case "@dockComponents":
			rows[i] = custom("", m.dockComponentsItem())
		case "@profile":
			rows[i] = custom("", m.profileItem())
		case "@calm":
			rows[i] = custom("appearance.calm", m.calmItem())
		case "@maxFPS":
			rows[i] = custom("appearance.max_fps", m.maxFPSItem())
		case "@showKeys":
			rows[i] = custom("debug.show_key_events", m.showKeysItem())
		case "@spotlight":
			rows[i] = custom("spotlight.enabled", m.spotlightItem())
		case "@screensaverEffect":
			rows[i] = custom("screensaver.effect", m.screensaverEffectItem())
		default:
			rows[i] = opt(p)
		}
	}
	return rows
}

func (m *OS) settingsCat(name string, paths []string) settingsCategory {
	return settingsCategory{Name: name, Items: m.resolveRows(m.settingRowsFromPaths(paths))}
}

func (m *OS) settingsCategories() []settingsCategory {
	appearance := m.settingsCat("Appearance", settingsAppearancePaths)
	backgrounds := m.settingsCat("Backgrounds", settingsBackgroundPaths)
	sidebar := m.settingsCat("Sidebar", settingsSidebarPaths)
	if m.agentsOn() {
		agentItem := m.resolveRows([]settingsRow{custom("", m.agentRowItem())})
		sidebar.Items = append(sidebar.Items[:4:4], append(agentItem, sidebar.Items[4:]...)...)
	}
	var folded []settingsRow
	agentSidebarRows := m.settingRowsFromPaths(settingsAgentSidebarPaths)
	if m.agentsSeen() {
		sidebar.Items = append(sidebar.Items, m.resolveRows(agentSidebarRows)...)
	} else {
		folded = append(folded, agentSidebarRows...)
	}
	left, right := m.sidebarSessionConfig(sidebarLeft), m.sidebarSessionConfig(sidebarRight)
	if left != nil && right != nil && left.Session != "" && right.Session != "" {
		sidebar.Items = nil
	} else if cfg := m.sidebarSessionConfig(m.legacySidebarEdge()); cfg != nil && cfg.Session != "" {
		sidebar.Items = sortx.DeleteFunc(sidebar.Items, func(item settingItem) bool {
			return item.Path == "appearance.sidebar.sections"
		})
	}
	sidebar.Items = append(m.sidebarSessionSettingItems(), sidebar.Items...)

	selection := m.settingsCat("Selection", settingsSelectionPaths)
	dock := m.settingsCat("Dock", settingsDockPaths)
	behavior := m.settingsCat("Behavior", settingsBehaviorPaths)

	alertRows := m.settingRowsFromPaths(settingsAlertPaths)
	alertRows = append(alertRows, m.machineOfferNeverItems()...)
	if m.agentsOn() {
		alertRows = append(alertRows, custom("", m.agentAlertsGroupItem()))
	}
	if m.agentsOn() && m.agentAlertsOpen() {
		alertRows = append(alertRows, agentAlertRows...)
		alertRows = append(alertRows, m.mailAlertRows()...)
	} else {
		folded = append(append(folded, agentAlertRows...), m.mailAlertRows()...)
	}
	notifications := settingsCategory{Name: "Alerts", Items: m.resolveRows(alertRows)}

	motionRows := make([]settingsRow, len(settingsMotionNames))
	for i, path := range settingsMotionNames {
		motionRows[i] = opt("motion." + path)
	}
	motion := settingsCategory{Name: "Motion", Items: m.resolveRows(motionRows)}

	startup := m.settingsCat("Startup", settingsStartupPaths)
	advanced := m.settingsCat("Advanced", settingsAdvancedPaths)
	spotlight := m.settingsCat("Spotlight", settingsSpotlightPaths)
	daemon := m.settingsCat("Daemon", settingsDaemonPaths)

	daemonAgentRows := m.settingRowsFromPaths(settingsDaemonAgentPaths)
	if m.agentsOn() {
		daemon.Items = append(daemon.Items[:2:2], append(m.resolveRows(daemonAgentRows), daemon.Items[2:]...)...)
	} else {
		folded = append(folded, daemonAgentRows...)
	}
	if m.DaemonRestartAvailable() {
		daemon.Items = append([]settingItem{m.restartDaemonItem()}, daemon.Items...)
	}
	if m.agentTokensAvailable() {
		daemon.Items = append(daemon.Items, m.agentTokensItem())
	}
	if m.trustedReposAvailable() {
		daemon.Items = append(daemon.Items, m.trustedReposItem(), m.accessItem())
	}

	tape := m.settingsCat("Tape", settingsTapePaths)
	screenshot := m.settingsCat("Screenshot", settingsScreenshotPaths)
	recording := m.settingsCat("Record", settingsRecordingPaths)
	screensaver := m.settingsCat("Saver", settingsSaverPaths)

	cats := []settingsCategory{
		appearance, m.styleCategory(), backgrounds, sidebar, selection, dock, behavior, motion,
		notifications, startup, screenshot, recording, screensaver, spotlight, advanced, daemon,
		m.hostsCategory(),
	}
	m.styleTab = 1
	m.agentsPage.tab = -1
	if m.agentsPageAvailable() {
		m.agentsPage.tab = len(cats)
		cats = append(cats, m.agentsCategory())
	}
	cats = m.placeGeneratedRows(append(cats, tape), folded)
	return m.withSettingsPage(cats)
}

func (m *OS) themeItem() settingItem {
	options := append([]string{themeNone}, theme.AvailableThemes()...)
	desc := "Color theme. Press enter to open the picker."
	if m.ConfigReadOnly {
		desc = "Color theme. Press enter to open the picker. Shared with every client on this server."
	}
	item := enumItem("Theme", desc, options,
		func() string {
			if id := theme.CurrentThemeID(); id != "" {
				return id
			}
			return themeNone
		},
		func(m *OS, v string) {
			m.applyTheme(v)
			m.setThemeSelection(v)
		})
	item.activate = func(m *OS) tea.Cmd { m.OpenThemePicker(); return nil }
	item.differs = differsFromDefault("appearance.theme", func(m *OS) string {
		if m.UserConfig != nil {
			return m.UserConfig.Appearance.Theme
		}
		return theme.CurrentThemeID()
	})
	return item
}

func (m *OS) glyphItem() settingItem {
	options := theme.AvailableGlyphSets()
	item := enumItem("Glyph set", "Shapes for the border, controls, rules and rail marks. Press enter to open the picker.",
		options,
		func() string { return theme.ActiveGlyphSetID() },
		func(m *OS, v string) { m.setOption("appearance.glyphs", v) })
	item.activate = func(m *OS) tea.Cmd { m.OpenGlyphPicker(); return nil }
	item.differs = differsFromDefault("appearance.glyphs", func(*OS) string { return theme.ActiveGlyphSetID() })
	return item
}

func (m *OS) screensaverEffectItem() settingItem {
	item := enumItem("Effect",
		"The animation the screen saver runs. Press enter to open the picker.",
		config.ScreensaverEffects,
		func() string { return m.screensaverConfig().EffectName() },
		func(m *OS, v string) { m.setOption("screensaver.effect", v) })
	item.activate = func(m *OS) tea.Cmd { return m.OpenEffectPicker() }
	item.differs = differsFromDefault("screensaver.effect", func(m *OS) string { return m.screensaverConfig().EffectName() })
	return item
}

func (m *OS) themeEditItem() settingItem {
	return settingItem{
		Label:   "Edit theme",
		Desc:    "Change the colours of the theme in use, and see them on the whole screen. Press enter to open the editor.",
		Control: controlEnum,
		value: func(m *OS) string {
			if id := theme.CurrentThemeID(); id != "" {
				return id
			}
			return themeNone
		},
		activate: func(m *OS) tea.Cmd {
			m.CloseSettings()
			m.OpenThemeEditor(theme.CurrentThemeID(), false, "")
			return nil
		},
	}
}

func (m *OS) shareLookItem() settingItem {
	return settingItem{
		Label:   "Share my look",
		Desc:    "Put your look and a screenshot in the setups discussion on GitHub. Press enter to start.",
		Control: controlEnum,
		value:   func(*OS) string { return "GitHub" },
		activate: func(m *OS) tea.Cmd {
			m.CloseSettings()
			return m.ShareLook("", "", "")
		},
	}
}

func (m *OS) dockComponentsItem() settingItem {
	return settingItem{
		Label:   "Components",
		Desc:    "The parts of the dock, in the order they draw. Press enter to edit.",
		Control: controlEnum,
		value: func(m *OS) string {
			if m.UserConfig == nil {
				return "default"
			}
			n := len(m.UserConfig.Dock.DockList("left")) +
				len(m.UserConfig.Dock.DockList("center")) +
				len(m.UserConfig.Dock.DockList("right"))
			return strconv.Itoa(n) + " placed"
		},
		activate: func(m *OS) tea.Cmd { m.OpenDockEditor(); return nil },
		Covers:   []string{"dock.left", "dock.center", "dock.right"},
	}
}

func (m *OS) sectionLayoutItem() settingItem {
	return settingItem{
		Path:    "appearance.sidebar.sections",
		Label:   "Sections",
		Desc:    "The rail's sections, in the order it stacks them. Press enter to edit.",
		Control: controlEnum,
		value: func(m *OS) string {
			n := sectionCount(m.sectionEntries(), m.agentsOn())
			if n == 1 {
				return "1 section"
			}
			return strconv.Itoa(n) + " sections"
		},
		activate: func(m *OS) tea.Cmd { m.OpenSectionEditor(); return nil },
		differs: differsFromDefault("appearance.sidebar.sections", func(m *OS) string {
			return m.optionValue("appearance.sidebar.sections")
		}),
	}
}

func (m *OS) agentRowItem() settingItem {
	return settingItem{
		Label:   "Agent row",
		Desc:    "The tokens an agent row shows, and the value rules that colour them. Set them in config.toml under [appearance.sidebar.agent_row].",
		Control: controlEnum,
		value: func(m *OS) string {
			spec := m.sidebarAgentRowSpec()
			if !spec.Custom() {
				return "default"
			}
			tokens := plural.Count(len(spec.Tokens), "token")
			if n := spec.RuleCount(); n > 0 {
				return tokens + ", " + plural.Count(n, "rule")
			}
			return tokens
		},
		activate: func(m *OS) tea.Cmd {
			path, err := config.GetConfigPath()
			if err != nil {
				path = "config.toml"
			}
			m.ShowNotification("Edit [appearance.sidebar.agent_row] in "+path, "info", m.Settings.NotificationDuration*2)
			return nil
		},
	}
}

func (m *OS) maxFPSItem() settingItem {
	current := func(m *OS) string {
		if strings.EqualFold(m.optionValue("appearance.max_fps"), config.FPSAuto) {
			return fpsAutoLabel
		}
		return strconv.Itoa(m.Settings.NormalFPS)
	}
	item := enumItem("Max FPS", "Highest frame rate tuios draws at. Your terminal and monitor can show fewer frames. A value above that is not smoother.", fpsOptions,
		func() string { return current(m) },
		func(m *OS, v string) {
			if v == fpsAutoLabel {
				v = config.FPSAuto
			}
			m.setOption("appearance.max_fps", v)
		})
	item.value = func(m *OS) string {
		v := current(m)
		if v == fpsAutoLabel {
			return fpsAutoLabel + " (" + strconv.Itoa(m.Settings.NormalFPS) + ")"
		}
		return v
	}
	item.differs = differsFromDefault("appearance.max_fps", func(m *OS) string { return m.optionValue("appearance.max_fps") })
	return item
}

func (m *OS) showKeysItem() settingItem {
	item := boolItem("Show keys", "Show each key you press in the bottom right corner.",
		func() bool { return m.ShowKeys },
		func(m *OS, v bool) {
			m.ShowKeys = v
			m.setOption("debug.show_key_events", strconv.FormatBool(v))
		})
	item.differs = differsFromDefault("debug.show_key_events", func(m *OS) string { return strconv.FormatBool(m.ShowKeys) })
	return item
}

var agentAlertRows = []settingsRow{
	opt("notifications.agent.enabled"),
	opt("notifications.agent.notify"),
	opt("notifications.agent.dock"),
	opt("notifications.agent.sound"),
	opt("notifications.agent.sound_mode"),
	opt("notifications.agent.sound_cooldown_seconds"),
	opt("notifications.agent.settle_seconds"),
	opt("notifications.agent.suppress_focused"),
	opt("notifications.agent.quiet_hours"),
	opt("notifications.agent.states.working"),
	opt("notifications.agent.states.idle"),
	opt("notifications.agent.states.done"),
	opt("notifications.agent.states.needs_input"),
	opt("notifications.agent.states.errored"),
}

func (m *OS) mailAlertRows() []settingsRow {
	return []settingsRow{
		custom("notifications.mail.enabled", m.mailAlertItem("notifications.mail.enabled", "Mail alerts",
			"Alert when an agent writes to you or sends a notice.",
			func(p config.MailAlertPolicy) bool { return p.Enabled })),
		custom("notifications.mail.notify", m.mailAlertItem("notifications.mail.notify", "Mail alert on the desktop",
			"Send a desktop notification for mail.",
			func(p config.MailAlertPolicy) bool { return p.Notify })),
		custom("notifications.mail.dock", m.mailAlertItem("notifications.mail.dock", "Mail alert in the dock",
			"Show mail in the dock. Click it to open the thread.",
			func(p config.MailAlertPolicy) bool { return p.Dock })),
		custom("notifications.mail.sound", m.mailAlertItem("notifications.mail.sound", "Mail alert sound",
			"Make a mail alert audible. The agent sound settings say how.",
			func(p config.MailAlertPolicy) bool { return p.Sound })),
		opt("notifications.mail.between_agents"),
	}
}

func (m *OS) mailAlertItem(path, label, desc string, get func(config.MailAlertPolicy) bool) settingItem {
	item := boolItem(label, desc+" Unset follows the agent row.",
		func() bool { return get(m.mailAlertPolicy()) },
		func(m *OS, v bool) { m.setOption(path, strconv.FormatBool(v)) })
	item.differs = func(m *OS) bool { return m.optionValue(path) != "" }
	item.reset = func(m *OS) { m.setOption(path, "") }
	item.resetShown = "the agent row"
	return item
}

func (m *OS) agentAlertsOpen() bool {
	if m.settingsAgentsOpen != nil {
		return *m.settingsAgentsOpen
	}
	return m.agentsSeen()
}

func (m *OS) agentAlertsGroupItem() settingItem {
	return settingItem{
		Label:   "Agents",
		Desc:    "Alerts about agents: which states alert, and how. The row stays folded until an agent runs here. Change this row to show or hide them.",
		Control: controlEnum,
		value: func(m *OS) string {
			if m.agentAlertsOpen() {
				return "shown"
			}
			return strconv.Itoa(len(agentAlertRows)+len(m.mailAlertRows())) + " hidden"
		},
		adjust: func(m *OS, _ int) {
			open := !m.agentAlertsOpen()
			m.settingsAgentsOpen = &open
		},
	}
}

func (m *OS) spotlightItem() settingItem {
	item := boolItem("Spotlight", "Light the area around the cursor and dim the rest.",
		func() bool { return m.SpotlightOn() },
		func(m *OS, v bool) {
			m.SetSpotlight(v)
			m.setOption("spotlight.enabled", strconv.FormatBool(v))
		})
	item.differs = differsFromDefault("spotlight.enabled", func(m *OS) string { return strconv.FormatBool(m.SpotlightOn()) })
	return item
}

func (m *OS) calmItem() settingItem {
	item := boolItem("Calm mode", "Stop motion and blinking. Show only messages that need you.",
		func() bool { return m.CalmOn() },
		func(m *OS, v bool) { m.SetCalm(v) })
	item.differs = differsFromDefault("appearance.calm", func(m *OS) string { return strconv.FormatBool(m.CalmOn()) })
	return item
}

// OpenSettings shows the settings overlay, initializing the theme registry so
// the theme list is populated.
//
// It opens where the person left it: the same tab, the same row, and the same
// search if one was open. The page is one a person comes back to while trying
// a change out, and reopening on the first tab sent them looking for the row
// they had just been on. The renderer clamps the remembered place if the rows
// have changed since.
func (m *OS) OpenSettings() {
	theme.EnsureRegistry()
	m.ShowSettings = true
	m.SettingsEditing = false
	m.settingsEdit.Set("")
	if m.settingsSearch.open {
		m.settingsSearch.hits = m.searchSettings(m.settingsCategories(), m.settingsSearch.query.String())
	}
}

// OpenSettingsAt opens the settings overlay on the named category, for the
// entry points that already know which part of the app the user is pointing at.
// The name is resolved against the live category list rather than an index: the
// list is built per call, so a hardcoded index would rot the moment a tab moves.
//
// An entry point that names a tab wants that tab, so a remembered search or
// row gives way to it.
func (m *OS) OpenSettingsAt(category string) {
	m.OpenSettings()
	m.clearSettingsPages()
	for i, c := range m.settingsCategories() {
		if c.Name == category {
			m.settingsSearch = settingsSearchState{}
			m.SettingsCategory = i
			m.settingsList.Cursor = 0
			m.settingsList.Scroll = 0
			return
		}
	}
}

// OpenSettingsAtRow opens the settings page on one row of one tab: where a
// command palette result for a setting goes.
func (m *OS) OpenSettingsAtRow(category, row int) {
	m.OpenSettings()
	m.clearSettingsPages()
	m.settingsSearch = settingsSearchState{}
	m.SettingsCategory = category
	m.settingsList.Cursor = row
	m.settingsList.Scroll = 0
}

// SettingsSetCategory switches to tab i, when there is one. The number keys
// come here.
func (m *OS) SettingsSetCategory(i int) {
	if i < 0 || i >= len(m.settingsCategories()) || i == m.SettingsCategory {
		return
	}
	m.clearSettingsPages()
	m.SettingsCategory = i
	m.settingsList.Cursor = 0
	m.settingsList.Scroll = 0
}

// CloseSettings hides the settings overlay.
func (m *OS) CloseSettings() {
	m.clearSettingsPages()
	m.ShowSettings = false
	m.SettingsEditing = false
	m.settingsEdit.Set("")
}

func (m *OS) settingsCurrentItems() []settingItem {
	cats := m.settingsCategories()
	if len(cats) == 0 {
		return nil
	}
	m.SettingsCategory = clampInt(m.SettingsCategory, 0, len(cats)-1)
	items := cats[m.SettingsCategory].Items
	if m.settingsSearch.open {
		items, _ = m.settingsSearchRows(cats)
	}
	if len(items) > 0 {
		m.settingsList.Cursor = clampInt(m.settingsList.Cursor, 0, len(items)-1)
	} else {
		m.settingsList.Cursor = 0
	}
	return items
}

// SettingsMove moves the row selection by delta under the list rule: one step
// off either end wraps, a page or a jump stops at the end. The renderer keeps
// the selection in view.
func (m *OS) SettingsMove(delta int) {
	items := m.settingsCurrentItems()
	m.settingsList.Cursor = m.listStep(m.settingsList.Cursor, delta, len(items))
}

// SettingsCursor is the settings row under the cursor.
func (m *OS) SettingsCursor() int { return m.settingsList.Cursor }

// SettingsRowCount is how many rows the list shows now.
func (m *OS) SettingsRowCount() int { return len(m.settingsCurrentItems()) }

// SettingsPageRows is how many rows a page key moves the settings list by:
// the rows the panel shows.
func (m *OS) SettingsPageRows() int {
	_, rows, _ := m.settingsLayout(m.settingsCategories())
	return max(rows, 1)
}

// SettingsNextCategory switches to the next settings tab, wrapping from the
// last to the first under the list rule.
func (m *OS) SettingsNextCategory() { m.settingsStepCategory(1) }

// SettingsPrevCategory switches to the previous settings tab, wrapping from
// the first to the last under the list rule.
func (m *OS) SettingsPrevCategory() { m.settingsStepCategory(-1) }

func (m *OS) settingsStepCategory(delta int) {
	cats := m.settingsCategories()
	next := m.listStep(m.SettingsCategory, delta, len(cats))
	if next == m.SettingsCategory {
		return
	}
	m.clearSettingsPages()
	m.SettingsCategory = next
	m.settingsList.Cursor = 0
	m.settingsList.Scroll = 0
}

// SettingsAdjust changes the focused setting by dir (-1 or +1) and persists it.
// Text (controlString) settings are edited inline rather than stepped, so the
// arrow keys are a no-op on them.
func (m *OS) SettingsAdjust(dir int) tea.Cmd {
	items := m.settingsCurrentItems()
	if len(items) == 0 {
		return nil
	}
	item := items[m.settingsList.Cursor]
	if item.Control == controlString || item.adjust == nil {
		return nil
	}
	m.settingsRecord(item, func() { item.adjust(m, dir) })
	return m.persistSettings()
}

// SettingsActivate runs a setting's activate hook if it has one (e.g. opening
// the theme picker), begins inline editing for a text setting, otherwise
// toggles/advances the value. Bound to Enter.
func (m *OS) SettingsActivate() tea.Cmd {
	items := m.settingsCurrentItems()
	if len(items) == 0 {
		return nil
	}
	item := items[m.settingsList.Cursor]
	if fn := item.activate; fn != nil {
		return fn(m)
	}
	if item.Control == controlString || m.settingsRowTakesANumber(item) {
		m.SettingsBeginEdit()
		return nil
	}
	return m.SettingsAdjust(1)
}

func (m *OS) settingsRowTakesANumber(item settingItem) bool {
	return item.Control == controlInt && item.setNum != nil && item.numMax > item.numMin
}

// SettingsEditingNumber reports whether the open editor is the number one, so
// the renderer knows to draw a slider and the input handler knows that the
// arrow keys move a value rather than nothing.
func (m *OS) SettingsEditingNumber() bool {
	if !m.SettingsEditing {
		return false
	}
	item, ok := m.settingsSelectedItem()
	return ok && m.settingsRowTakesANumber(item)
}

func (m *OS) settingsSelectedItem() (settingItem, bool) {
	items := m.settingsCurrentItems()
	if m.settingsList.Cursor < 0 || m.settingsList.Cursor >= len(items) {
		return settingItem{}, false
	}
	return items[m.settingsList.Cursor], true
}

// SettingsEditNumberRange is the ends the open number editor validates and
// slides between, and whether there is one open at all.
func (m *OS) SettingsEditNumberRange() (lo, hi int, ok bool) {
	item, found := m.settingsSelectedItem()
	if !found || !m.SettingsEditingNumber() {
		return 0, 0, false
	}
	return item.numMin, item.numMax, true
}

// SettingsEditNumberValue is the number in the editor's buffer, clamped to the
// row's range, and whether the buffer holds a number at all.
//
// An empty buffer is not a number and not an error either: it is what is left
// after clearing the field to type a new one, and the slider keeps showing the
// value the setting still has while that happens.
func (m *OS) SettingsEditNumberValue() (int, bool) {
	lo, hi, ok := m.SettingsEditNumberRange()
	if !ok {
		return 0, false
	}
	v, err := strconv.Atoi(strings.TrimSpace(m.settingsEdit.String()))
	if err != nil {
		return 0, false
	}
	return clampInt(v, lo, hi), true
}

// SettingsEditNumberSlide moves the number in the editor by one step and
// rewrites the buffer, which is the slider half of the editor.
//
// It works on the buffer rather than on the setting, so a slide and a typed
// digit are edits to the same thing and Esc abandons both together.
func (m *OS) SettingsEditNumberSlide(dir int) {
	item, found := m.settingsSelectedItem()
	if !found || !m.SettingsEditingNumber() {
		return
	}
	cur, ok := m.SettingsEditNumberValue()
	if !ok {
		cur = settingsNumberOf(item.value(m))
	}
	step := 1
	if span := item.numMax - item.numMin; span > 200 {
		step = span / 100
	}
	m.settingsEdit.Set(strconv.Itoa(clampInt(cur+dir*step, item.numMin, item.numMax)))
}

func settingsNumberOf(text string) int {
	end := 0
	for end < len(text) && (text[end] == '-' || (text[end] >= '0' && text[end] <= '9')) {
		end++
	}
	v, err := strconv.Atoi(text[:end])
	if err != nil {
		return 0
	}
	return v
}

// SettingsEditActive reports whether a text setting is currently being edited.
func (m *OS) SettingsEditActive() bool { return m.SettingsEditing }

// SettingsBeginEdit starts inline editing of the focused text setting, seeding
// the buffer with its current value.
func (m *OS) SettingsBeginEdit() {
	items := m.settingsCurrentItems()
	if len(items) == 0 {
		return
	}
	item := items[m.settingsList.Cursor]
	if item.Control != controlString && !m.settingsRowTakesANumber(item) {
		return
	}
	m.SettingsEditing = true
	m.settingsEdit.Set(item.value(m))
	if item.Control == controlInt {
		m.settingsEdit.Set(strconv.Itoa(settingsNumberOf(m.settingsEdit.String())))
	}
}

// SettingsEditAppend types text at the edit field's caret, as a paste does.
// A number field takes digits and a minus only.
func (m *OS) SettingsEditAppend(s string) {
	if m.SettingsEditing {
		lineInsert(&m.settingsEdit, s, m.settingsEditClean)
	}
}

// SettingsEditKey applies one key press to the edit field (see lineKey). A
// number field takes digits and a minus only: a number editor that accepts
// letters is one that refuses the value on enter for a reason the person
// cannot see while typing it.
func (m *OS) SettingsEditKey(key, text string) {
	if m.SettingsEditing {
		lineKey(&m.settingsEdit, key, text, m.settingsEditClean)
	}
}

// SettingsEditClear empties the edit field.
func (m *OS) SettingsEditClear() {
	if m.SettingsEditing {
		m.settingsEdit.Set("")
	}
}

func (m *OS) settingsEditClean(text string) string {
	text = cleanControl(text)
	if m.SettingsEditingNumber() {
		for _, r := range text {
			if (r < '0' || r > '9') && r != '-' {
				return ""
			}
		}
	}
	return text
}

// SettingsEditCancel abandons the edit without applying it.
func (m *OS) SettingsEditCancel() {
	m.SettingsEditing = false
	m.settingsEdit.Set("")
}

// SettingsEditCommit applies the edited (trimmed) value to the focused text
// setting and persists it.
func (m *OS) SettingsEditCommit() tea.Cmd {
	if !m.SettingsEditing {
		return nil
	}
	value := strings.TrimSpace(m.settingsEdit.String())
	items := m.settingsCurrentItems()
	if len(items) > 0 {
		item := items[m.settingsList.Cursor]
		m.settingsRecord(item, func() {
			switch {
			case m.settingsRowTakesANumber(item):
				if v, err := strconv.Atoi(value); err == nil {
					item.setNum(m, clampInt(v, item.numMin, item.numMax))
				}
			case item.setStr != nil:
				item.setStr(m, value)
			}
		})
	}
	m.SettingsEditing = false
	m.settingsEdit.Set("")
	return m.persistSettings()
}
