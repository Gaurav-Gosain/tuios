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

var settingsByGroup map[string][]settingsRow

func init() {
	settingsByGroup = map[string][]settingsRow{
		"Appearance": {
			{path: "agents.enabled", label: "Agent features"},
			{path: "appearance.theme", build: (*OS).themeItem},
			{build: (*OS).themeEditItem},
			{path: "appearance.theme_light", label: "Light theme"},
			{path: "appearance.glyphs", label: "Glyph set", build: (*OS).glyphItem},
			{build: (*OS).shareLookItem},
			{path: "appearance.border_style"},
			{path: "appearance.frame_panels", label: "Frame panels"},
			{path: "appearance.pane_overlays", label: "Overlays like panes"},
			{path: "appearance.overlay_border_color"},
			{path: "appearance.window_title_position", label: "Window title"},
			{path: "appearance.window_title_style", label: "Title style"},
			{path: "appearance.window_title_align", label: "Title place"},
			{path: "appearance.window_title_format"},
			{path: "appearance.host_title"},
			{path: "appearance.shared_borders", build: (*OS).sharedBordersItem},
			{path: "appearance.hide_window_buttons", label: "Window buttons"},
			{path: "appearance.window_button_style"},
			{path: "appearance.window_button_position"},
			{path: "appearance.hide_scrollbar", label: "Scrollbar"},
			{path: "appearance.scrollbar.style", label: "Scrollbar style"},
			{path: "appearance.scrollbar.tint"},
			{path: "appearance.scrollbar.thumb"},
			{path: "appearance.scrollbar.track"},
			{path: "appearance.time_marks", label: "Time marks"},
			{path: "appearance.border_focused_color"},
			{path: "appearance.border_focused_color_window"},
			{path: "appearance.border_focused_color_terminal"},
			{path: "appearance.border_unfocused_color"},
			{path: "appearance.border_focused_gradient", label: "Focused border gradient"},
			{path: "appearance.border_gradient_angle", label: "Gradient angle"},
			{path: "appearance.chrome.accent"},
			{path: "appearance.chrome.accent_bright"},
			{path: "appearance.chrome.success"},
			{path: "appearance.chrome.warning"},
			{path: "appearance.chrome.error"},
			{path: "appearance.chrome.info"},
			{path: "appearance.chrome.surface"},
			{path: "appearance.chrome.canvas"},
			{path: "appearance.chrome.panel"},
			{path: "appearance.chrome.card"},
			{path: "appearance.gap", label: "Pane gap", build: (*OS).paneGapItem},
			{path: "appearance.tiling_scheme"},
			{path: "appearance.drop_preview", label: "Drop preview"},
			{path: "appearance.drop_preview_delay", label: "Drop preview delay"},
			{path: "appearance.master_ratio", build: (*OS).masterRatioItem},
			{path: "appearance.master_position"},
			{path: "appearance.master_count"},
			{path: "appearance.master_grid"},
			{path: "appearance.scroll_column_width", build: (*OS).scrollColumnWidthItem},
			{path: "appearance.scroll_column_max", label: "Column width cap"},
			{path: "appearance.dim_unfocused"},
			{path: "appearance.multi_copy_dim", label: "Multi copy dim"},
			{path: "appearance.copy_search_max_matches", label: "Search match limit"},
			{path: "appearance.dim_foreground"},
			{path: "appearance.dim_multifocus"},
			{path: "appearance.modal_dim", label: "Dim behind panels"},
			{path: "appearance.popup_dim", label: "Dim behind popups"},
			{path: "appearance.panel_padding"},
			{path: "appearance.zen_mode"},
			{path: "appearance.zen_reveal_ms", label: "Zen reveal delay"},
			{path: "appearance.links", label: "Links"},
			{path: "appearance.link_click", label: "Link click"},
			{path: "appearance.link_hover"},
			{path: "appearance.link_label"},
			{path: "appearance.link_opener", label: "Link opener"},
			{path: "appearance.link_forward", label: "Forward far localhost links"},
			{path: "appearance.link_forward_ask", label: "Ask before a link forward"},
			{path: "appearance.port_detect", label: "Open ports"},
			{path: "appearance.session_colors", label: "Session colors"},
			{path: "appearance.session_border", label: "Session border"},
			{path: "appearance.session_agent_title", label: "Agent title for sessions"},
		},
		"Backgrounds": {
			{path: "appearance.background"},
			{path: "appearance.pane_background"},
			{path: "appearance.desktop_background"},
			{path: "appearance.window_chrome_background"},
			{path: "appearance.dock_background"},
			{path: "appearance.sidebar.background"},
		},
		"Sidebar": {
			{path: "appearance.sidebar.enabled", label: "Sidebar"},
			{path: "appearance.sidebar.per_session", label: "Sidebar per session"},
			{path: "appearance.sidebar.position", label: "Position"},
			{path: "appearance.sidebar.width", label: "Width"},
			{path: "appearance.sidebar.sections", label: "Sections", build: (*OS).sectionLayoutItem},
			{path: "appearance.sidebar.header_case"},
			{path: "appearance.sidebar.row_style", label: "Current row"},
			{path: "appearance.sidebar.header_style", label: "Section headers"},
			{path: "appearance.sidebar.cursor_background"},
			{path: "appearance.sidebar.density", label: "Section spacing"},
			{path: "appearance.sidebar.show_glyphs"},
			{path: "appearance.sidebar.show_counts"},
			{path: "appearance.sidebar.files_button"},
			{path: "appearance.sidebar.show_numbers"},
			{path: "appearance.sidebar.file_icons", label: "File icons"},
			{path: "appearance.sidebar.file_icon_colors", label: "File icon colors"},
			{path: "appearance.sidebar.files_git_status", label: "Git marks on files"},
			{path: "appearance.sidebar.folder_click", label: "Click a folder"},
			{path: "appearance.sidebar.file_drag", label: "Drag a file into a pane"},
			{path: "appearance.sidebar.files_style", label: "Files style"},
			{path: "appearance.sidebar.editor", label: "File editor"},
			{path: "appearance.sidebar.file_actions", label: "File actions"},
			{path: "appearance.sidebar.file_delete", label: "Delete sends to"},
			{path: "files.open_copy_ask_mb", label: "Ask before a far copy above (MiB)"},
			{path: "files.open_copy_max_mb", label: "Largest far copy (MiB)"},
			{path: "files.open_copy_keep_days", label: "Keep far copies (days)"},
			{path: "files.remote.enabled", label: "Files of other machines"},
			{path: "files.remote.preview", label: "Preview a far path"},
			{path: "files.remote.menu", label: "Far rows on the path menu"},
			{path: "files.remote.open_system", label: "Open a far file here"},
			{path: "files.remote.read_only", label: "Far copies are read-only"},
			{path: "files.remote.copy_here", label: "Copy a far file here"},
			{path: "files.remote.preview_ask_mb", label: "Ask before a far preview above (MiB)"},
			{path: "files.remote.cache_mb", label: "Far copy cache size (MiB)"},
			{path: "files.drop_keep_hours"},
			{path: "files.drop_keep_mb"},
			{path: "appearance.sidebar.group_main", label: "Separate repository row"},
			{path: "appearance.sidebar.marquee"},
			{path: "appearance.sidebar.marquee_pause_ms", label: "Marquee pause"},
			{path: "appearance.sidebar.marquee_step_ms", label: "Marquee step"},
			{path: "appearance.sidebar.peek"},
			{path: "appearance.sidebar.tooltips"},
			{path: "appearance.sidebar.git_refresh_ms", label: "Git refresh"},
			{path: "appearance.git_dirty", label: "Git dirty counts"},
			{path: "appearance.global_session", label: "Global session"},
		},
		"Sidebar agents": {
			{path: "appearance.sidebar.agent_rest_fold", label: "Fold agents at rest after"},
			{path: "appearance.sidebar.done_hold", label: "Keep the done mark for"},
			{path: "appearance.sidebar.subagent_rows", label: "Show subagents as"},
			{path: "appearance.sidebar.subagent_collapse", label: "Subagent heading"},
			{path: "appearance.sidebar.subagent_fields", label: "Subagent fields"},
			{path: "appearance.sidebar.subagent_max_rows", label: "Subagent row limit"},
			{path: "appearance.sidebar.subagent_hide_finished", label: "Hide finished subagents after"},
		},
		"Selection": {
			{path: "appearance.selection.bg"},
			{path: "appearance.selection.fg"},
			{path: "appearance.selection.bold"},
			{path: "appearance.selection.search_bg"},
			{path: "appearance.selection.search_fg"},
			{path: "appearance.selection.match_bg"},
			{path: "appearance.selection.match_fg"},
			{path: "appearance.selection.cursor_bg"},
			{path: "appearance.selection.cursor_fg"},
			{path: "appearance.selection.flash"},
			{path: "appearance.selection.flash_ms"},
			{path: "appearance.selection.flash_style"},
			{path: "appearance.selection.flash_color"},
			{path: "appearance.selection.multi_format"},
			{path: "appearance.selection.copy_entry"},
			{path: "appearance.selection.osc52_write"},
			{path: "paste_buffers.limit", label: "Paste buffers to keep"},
			{path: "paste_buffers.max_kb", label: "Paste buffer size limit"},
			{path: "hints.builtins", label: "Hint patterns"},
			{path: "hints.alphabet", label: "Hint letters"},
			{path: "hints.open", label: "Ctrl opens a hint"},
			{path: "hints.dim", label: "Dim around hints"},
			{path: "hints.all_panes", label: "Hints on all panes"},
			{path: "panes.label_keys", label: "Pane label keys"},
			{path: "panes.navigator_layout", label: "Navigator layout"},
			{path: "panes.navigator_search"},
			{path: "panes.drag_and_drop"},
			{path: "panes.drag_and_drop_desktop"},
			{path: "path_picker.show_hidden", label: "Path picker hidden files"},
		},
		"Dock": {
			{path: "appearance.dockbar_position", label: "Dock position"},
			{build: (*OS).dockComponentsItem},
			{path: "appearance.show_clock", label: "Clock"},
			{path: "appearance.clock_format"},
			{path: "dock.clock.format", label: "Dock clock format"},
			{path: "appearance.show_cpu", label: "CPU meter"},
			{path: "appearance.show_ram", label: "RAM meter"},
			{path: "dock.meter_interval_ms", label: "Meter interval"},
			{path: "appearance.dock_workspace_tabs", label: "Workspace tabs"},
			{path: "appearance.dock_workspace_tab_format", label: "Workspace tab format"},
			{path: "appearance.dock_workspace_tooltip", label: "Workspace name on hover"},
			{path: "appearance.tooltip_delay_ms", label: "Tooltip delay"},
			{path: "appearance.dock_workspace_label_max", label: "Workspace label cap"},
			{path: "appearance.dock_pill_caps", label: "Pill caps"},
			{path: "appearance.dock_prefix_indicator", label: "Prefix indicator"},
			{path: "appearance.dock_mode_icon_window", label: "Window mode icon"},
			{path: "appearance.dock_mode_icon_terminal", label: "Terminal mode icon"},
			{path: "appearance.dock_mode_icon_tiling", label: "Tiling mode icon"},
			{path: "appearance.dock_mode_pill", label: "Mode pill"},
			{path: "appearance.window_mode_indicator", label: "Window mode indicator"},
			{path: "appearance.dock_mode_split_letter", label: "Split letter"},
			{path: "appearance.dock_compact", label: "Compact dock"},
		},
		"Behavior": {
			{build: (*OS).profileItem},
			{path: "appearance.calm", label: "Calm mode", build: (*OS).calmItem},
			{path: "appearance.motion", label: "Motion"},
			{path: "appearance.animation_speed", label: "Animation speed"},
			{path: "appearance.theme_transition", label: "Theme transition"},
			{path: "appearance.theme_transition_duration", label: "Theme transition time (ms)"},
			{path: "appearance.confirm_close", label: "Confirm pane close"},
			{path: "appearance.confirm_quit", label: "Confirm quit"},
			{path: "appearance.whichkey_enabled", label: "Which-key"},
			{path: "appearance.whichkey_position", label: "Which-key position"},
			{path: "appearance.whichkey_delay_ms", label: "Which-key delay"},
			{path: "appearance.wrap_lists", label: "Wrap lists at the ends"},
			{path: "appearance.focus_follows_mouse"},
			{path: "appearance.focus_follows_mouse_pause", label: "Key that pauses focus follows mouse"},
			{path: "appearance.paste_preview"},
			{path: "appearance.paste_preview_ms", label: "Paste card time"},
			{path: "keybindings.window_mode", label: "Window mode"},
			{path: "appearance.click_to_type"},
			{path: "appearance.auto_enter_terminal_on_focus", label: "Type in a pane when focus moves to it"},
			{path: "appearance.nvim_navigation"},
			{path: "appearance.focus_wrap", label: "Focus wraps at the edge"},
			{path: "appearance.alt_drag", label: "Alt-drag to move"},
			{path: "appearance.right_click_opens_menu", label: "Right-click menu"},
			{path: "mouse.double_click_ms", label: "Double click interval"},
			{path: "mouse.drag_threshold", label: "Drag threshold"},
			{path: "appearance.new_window_inherit_cwd", label: "Inherit directory"},
			{path: "appearance.new_window_follow_ssh", label: "Follow ssh"},
			{path: "appearance.niri_reverse_scroll", label: "Reverse scroll"},
			{path: "appearance.niri_scroll_cells", label: "Strip scroll step"},
			{path: "appearance.niri_scroll_snap", label: "Strip snap"},
			{path: "appearance.niri_click_reveals", label: "Click reveals column"},
			{path: "appearance.niri_hover_reveals", label: "Hover reveals column"},
			{path: "appearance.prefix_repeat_time"},
			{path: "appearance.chord_timeout_ms", label: "Chord timeout"},
			{path: "appearance.max_fps", build: (*OS).maxFPSItem},
			{path: "appearance.cell_frames"},
			{path: "appearance.idle_fps", label: "Idle poll rate"},
			{path: "appearance.preferred_shell"},
			{path: "shell.integration", label: "Shell integration"},
			{path: "shell.login", label: "Login shell"},
			{path: "agents.fold_working", label: "Fold Working"},
			{path: "agents.answer_advance", label: "Next after an answer"},
			{path: "agents.view_list", label: "Agent list"},
			{path: "agents.map_layout", label: "Map layout"},
			{path: "agents.mermaid", label: "Mermaid diagrams"},
			{path: "agents.askpass"},
			{path: "agents.name_hint", label: "Agents name their panes"},
			{path: "agents.reply_markers", label: "Reply markers"},
			{path: "agents.acp_version", label: "ACP version"},
			{path: "agents.list_width", label: "Agent list width"},
			{path: "agents.card_preview", label: "Task card preview"},
			{path: "agents.card_preview_width", label: "Task card preview width"},
			{path: "agents.reply_rows", label: "Reply rows"},
			{path: "agents.ask_wait_seconds"},
			{path: "agents.undo_window_seconds"},
			{path: "agents.max_depth", label: "Deepest started pane"},
			{path: "review.focus", label: "Review opens on"},
			{path: "review.scope", label: "Review shows"},
			{path: "pip.width", label: "Picture-in-picture width"},
			{path: "pip.height", label: "Picture-in-picture height"},
			{path: "pip.corner", label: "Picture-in-picture corner"},
		},
		"Alerts": {
			{path: "notifications.duration", label: "Info duration"},
			{path: "notifications.warning_duration", label: "Warning duration"},
			{path: "notifications.error_duration", label: "Error duration"},
			{path: "notifications.error_sticky", label: "Errors wait for esc"},
			{path: "notifications.rate_limit_ms", label: "Notification rate limit"},
			{path: "notifications.bell_rate_limit_ms", label: "Bell rate limit"},
			{path: "notifications.bell", label: "Pane bell"},
			{path: "notifications.style", label: "Message style"},
			{path: "notifications.level", label: "Messages shown"},
			{path: "notifications.log_hidden", label: "Log hidden messages"},
			{path: "notifications.machine_offer", label: "Offer to add machines"},
		},
		"Motion": {
			{path: "motion.workspace", label: "Workspace switch"},
			{path: "motion.workspace_ms", label: "Workspace switch time (ms)"},
			{path: "motion.layout", label: "Pane moves"},
			{path: "motion.layout_ms", label: "Pane move time (ms)"},
			{path: "motion.zoom", label: "Zoom"},
			{path: "motion.zoom_ms", label: "Zoom time (ms)"},
			{path: "motion.overlays", label: "Overlay fade"},
			{path: "motion.overlays_ms", label: "Overlay fade time (ms)"},
			{path: "motion.sidebar", label: "Sidebar shimmer"},
			{path: "motion.scroll", label: "Scrolling layout"},
			{path: "motion.scroll_ms", label: "Scrolling layout time (ms)"},
			{path: "motion.copy", label: "Copy sweep motion"},
			{path: "motion.confetti", label: "Confetti"},
		},
		"Startup": {
			{path: "startup.open_default_window"},
			{path: "startup.tiled", label: "Start tiled"},
			{path: "startup.layout"},
			{path: "startup.start_in_terminal_mode"},
			{path: "startup.release_notes", label: "Release notes after an update"},
			{path: "startup.tours", label: "Offer a tour to new people and after an update"},
			{path: "startup.daemon", label: "Daemon by default"},
			{path: "startup.session", label: "Start session"},
			{path: "startup.window", label: "Start pane"},
		},
		"Advanced": {
			{path: "appearance.scrollback_lines"},
			{path: "appearance.scrollback_keep_on_clear"},
			{path: "appearance.scroll_lines"},
			{path: "appearance.copy_on_select"},
			{path: "appearance.word_characters"},
			{path: "appearance.zoom_size", label: "Zoom size"},
			{path: "appearance.zoom_peek_columns", label: "Zoom peek columns"},
			{path: "appearance.zoom_borderless", label: "Borderless zoom"},
			{path: "appearance.zoom_follows_focus", label: "Zoom follows focus"},
			{path: "appearance.scroll_zoom_follows_focus", label: "Zoom follows focus in scrolling columns"},
			{path: "appearance.window_button_zoom", label: "Tiled zoom button"},
			{path: "appearance.zoom_max_width", label: "Zoom width"},
			{path: "appearance.kitty_placeholders", label: "Kitty placeholders"},
			{path: "appearance.image_symbols", label: "Images as text"},
			{path: "debug.show_key_events", label: "Show keys", build: (*OS).showKeysItem},
			{path: "debug.show_key_count", label: "Keys kept"},
		},
		"Spotlight": {
			{path: "spotlight.enabled", build: (*OS).spotlightItem},
			{path: "spotlight.follow"},
			{path: "spotlight.radius"},
			{path: "spotlight.dim"},
			{path: "spotlight.edge"},
			{path: "spotlight.shake", label: "Shake to toggle"},
		},
		"Daemon": {
			{path: "daemon.log_level", label: "Log level"},
			{path: "daemon.window_size", label: "Session size"},
			{path: "daemon.keep_awake"},
			{path: "awake.animation"},
			{path: "daemon.client_follows_upgrade"},
			{path: "daemon.persist_scrollback"},
			{path: "daemon.persist_scrollback_lines"},
			{path: "daemon.persist_scrollback_kb"},
			{path: "daemon.pane_log_dir"},
			{path: "daemon.pane_log_max_mb"},
			{path: "daemon.pane_log_keep"},
			{path: "daemon.cleanup_seconds"},
			{path: "daemon.pr_poll_seconds"},
			{path: "daemon.transfer_keep_seconds"},
			{path: "daemon.save_seconds"},
			{path: "daemon.exec_timeout_seconds"},
			{path: "daemon.reconnect_seconds"},
			{path: "daemon.host_heartbeat_seconds"},
			{path: "daemon.host_heartbeat_timeout_seconds"},
			{path: "daemon.host_call_timeout_seconds"},
			{path: "daemon.trp_max_sessions", label: "TRP sessions per key"},
			{path: "daemon.trp_max_verbs", label: "TRP verbs per key"},
			{path: "daemon.trp_max_daemon_conns", label: "TRP daemon connections per key"},
			{path: "daemon.trp_max_attaches", label: "TRP attaches per key"},
			{path: "daemon.trp_attach_memory_mb", label: "TRP attach memory per key"},
			{path: "daemon.trp_hold_minutes", label: "TRP session hold"},
			{path: "rex.list"},
			{path: "rex.bridge"},
			{path: "rex.server"},
			{path: "scratch.width", label: "Scratch width"},
			{path: "scratch.height", label: "Scratch height"},
			{path: "launcher.gui_command", label: "Launcher GUI command"},
			{path: "launcher.keep_open", label: "Keep launched panes open"},
			{path: "workspaces.return_when_empty", label: "Go back from an empty workspace"},
			{path: "workspaces.new_window_when_empty", label: "Open a pane on an empty workspace"},
			{path: "worktree.path", label: "Worktree folder"},
			{path: "worktree.setup", label: "Worktree setup command"},
			{path: "worktree.setup_async", label: "Start the agent during setup"},
		},
		"Daemon agents": {
			{path: "daemon.agent_autodetect"},
			{path: "daemon.agent_detect_seconds"},
			{path: "daemon.agent_stall_seconds"},
			{path: "daemon.subagent_fade_seconds"},
			{path: "daemon.dispatch_ready_seconds"},
			{path: "daemon.resume_agents"},
			{path: "daemon.resume_programs"},
			{path: "daemon.stop_leftovers"},
			{path: "daemon.agent_memory_mb"},
			{path: "tasks.auto_stage", label: "Move task cards"},
			{path: "tasks.machine_cap", label: "Agents before Any machine looks elsewhere"},
			{path: "tasks.attachment_max_mib", label: "Largest file on a card (MiB)"},
			{path: "tasks.attachments_per_card", label: "Attachments on one card"},
			{path: "tasks.attachment_session_mib", label: "Card files in one session (MiB)"},
		},
		"Tape": {
			{path: "tape.autorun"},
			{path: "tape.auto_review", label: "Auto-open review"},
			{path: "tape.show_status", label: "Show tape status"},
			{path: "tape.banner_ms", label: "Tape banner time"},
			{path: "tape.done_linger_ms", label: "Tape DONE time"},
		},
		"Screenshot": {
			{path: "screenshot.format"},
			{path: "screenshot.frame"},
			{path: "screenshot.background"},
			{path: "screenshot.controls"},
			{path: "screenshot.title_format"},
			{path: "screenshot.padding"},
			{path: "screenshot.radius"},
			{path: "screenshot.shadow"},
			{path: "screenshot.scale"},
			{path: "screenshot.font_family"},
			{path: "screenshot.cursor"},
			{path: "screenshot.copy"},
			{path: "screenshot.preview"},
		},
		"Record": {
			{path: "recording.fps", label: "Frames a second"},
			{path: "recording.directory", label: "Recording folder"},
			{path: "recording.frames", label: "PNG frames"},
			{path: "recording.badge", label: "Recording badge"},
		},
		"Saver": {
			{path: "screensaver.enabled"},
			{path: "screensaver.idle_minutes"},
			{path: "screensaver.effect", build: (*OS).screensaverEffectItem},
			{path: "screensaver.while_busy"},
		},
		"Agent alerts": {
			{path: "notifications.agent.enabled", label: "Agent alerts"},
			{path: "notifications.agent.notify", label: "Agent alert on the desktop"},
			{path: "notifications.agent.dock", label: "Agent alert in the dock"},
			{path: "notifications.agent.sound", label: "Agent alert sound"},
			{path: "notifications.agent.sound_mode", label: "How an alert sounds"},
			{path: "notifications.agent.sound_cooldown_seconds", label: "Gap between sounds"},
			{path: "notifications.agent.settle_seconds", label: "Wait before alerting"},
			{path: "notifications.agent.suppress_focused", label: "Skip the pane you are in"},
			{path: "notifications.agent.quiet_hours", label: "Agent quiet hours"},
			{path: "notifications.agent.states.working", label: "Alert when it starts work"},
			{path: "notifications.agent.states.idle", label: "Alert when it goes quiet"},
			{path: "notifications.agent.states.done", label: "Alert when it finishes"},
			{path: "notifications.agent.states.needs_input", label: "Alert when it waits for you"},
			{path: "notifications.agent.states.errored", label: "Alert when it fails"},
		},
	}
}

func (m *OS) settingsCat(name string) settingsCategory {
	return settingsCategory{Name: name, Items: m.resolveRows(settingsByGroup[name])}
}

func (m *OS) settingsCategories() []settingsCategory {
	appearance := m.settingsCat("Appearance")
	backgrounds := m.settingsCat("Backgrounds")
	sidebar := m.settingsCat("Sidebar")
	if m.agentsOn() {
		agentItem := m.resolveRows([]settingsRow{custom("", m.agentRowItem())})
		sidebar.Items = append(sidebar.Items[:4:4], append(agentItem, sidebar.Items[4:]...)...)
	}
	var folded []settingsRow
	agentSidebarRows := settingsByGroup["Sidebar agents"]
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

	selection := m.settingsCat("Selection")
	dock := m.settingsCat("Dock")
	behavior := m.settingsCat("Behavior")

	alertRows := settingsByGroup["Alerts"]
	alertRows = append(alertRows, m.machineOfferNeverItems()...)
	if m.agentsOn() {
		alertRows = append(alertRows, custom("", m.agentAlertsGroupItem()))
	}
	if m.agentsOn() && m.agentAlertsOpen() {
		alertRows = append(alertRows, settingsByGroup["Agent alerts"]...)
		alertRows = append(alertRows, m.mailAlertRows()...)
	} else {
		folded = append(append(folded, settingsByGroup["Agent alerts"]...), m.mailAlertRows()...)
	}
	notifications := settingsCategory{Name: "Alerts", Items: m.resolveRows(alertRows)}

	motion := m.settingsCat("Motion")
	startup := m.settingsCat("Startup")
	advanced := m.settingsCat("Advanced")
	spotlight := m.settingsCat("Spotlight")
	daemon := m.settingsCat("Daemon")

	daemonAgentRows := settingsByGroup["Daemon agents"]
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

	tape := m.settingsCat("Tape")
	screenshot := m.settingsCat("Screenshot")
	recording := m.settingsCat("Record")
	screensaver := m.settingsCat("Saver")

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
	desc := "Color theme. Press enter to open the picker."
	if m.ConfigReadOnly {
		desc = "Color theme. Press enter to open the picker. Shared with every client on this server."
	}
	get := func() string {
		if id := theme.CurrentThemeID(); id != "" {
			return id
		}
		return themeNone
	}
	ids := theme.AvailableThemes()
	options := make([]string, 1+len(ids))
	options[0] = themeNone
	copy(options[1:], ids)
	item := settingItem{
		Label:   "Theme",
		Desc:    desc,
		Options: options,
		Control: controlEnum,
		value:   func(_ *OS) string { return get() },
		adjust: func(m *OS, dir int) {
			v := cycleEnum(options, get(), dir)
			m.applyTheme(v)
			m.setThemeSelection(v)
		},
	}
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
			return strconv.Itoa(len(settingsByGroup["Agent alerts"])+len(m.mailAlertRows())) + " hidden"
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
	item := &items[m.settingsList.Cursor]
	if item.Control == controlBool && item.adjust == nil && item.activate != nil {
		return item.activate(m)
	}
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
	item := &items[m.settingsList.Cursor]
	if fn := item.activate; fn != nil {
		return fn(m)
	}
	if item.Control == controlString || m.settingsRowTakesANumber(item) {
		m.SettingsBeginEdit()
		return nil
	}
	return m.SettingsAdjust(1)
}

func (m *OS) settingsRowTakesANumber(item *settingItem) bool {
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

func (m *OS) settingsSelectedItem() (*settingItem, bool) {
	items := m.settingsCurrentItems()
	if m.settingsList.Cursor < 0 || m.settingsList.Cursor >= len(items) {
		return nil, false
	}
	return &items[m.settingsList.Cursor], true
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
	item := &items[m.settingsList.Cursor]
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
	if !m.SettingsEditing {
		return nil
	}
	if len(items) > 0 {
		item := &items[m.settingsList.Cursor]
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
