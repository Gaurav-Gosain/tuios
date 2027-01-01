package config

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
)

// TestPackedTablesFollowTheConstants holds options_specs.json and
// file_keys_data.json to the Go lists and limits that the code reads. The JSON
// files hold plain values, so a word added to DockbarPositions, or a new
// MaxFPSCap, does not reach the settings panel, the docs and the checks until
// the JSON says it too.
func TestPackedTablesFollowTheConstants(t *testing.T) {
	type row struct {
		accepted  []string
		def, desc string
		min, max  int
	}
	rows := map[string]row{}
	for _, k := range loadFileKeys() {
		rows[k.Path] = row{accepted: k.Accepted, def: k.Default, desc: k.Description}
	}
	for _, o := range optionSpecsLoaded() {
		rows[o.Path] = row{accepted: o.Accepted, def: o.Default, desc: o.Description, min: o.Min, max: o.Max}
	}
	get := func(path string) row {
		r, ok := rows[path]
		if !ok {
			t.Errorf("%s: no entry in the packed tables", path)
		}
		return r
	}
	goDuration := func(d time.Duration) string {
		return strings.TrimSuffix(strings.TrimSuffix(d.String(), "0s"), "0m")
	}

	for path, want := range map[string][]string{
		"appearance.border_style":                 BorderStyles,
		"appearance.zen_mode":                     ZenModeModes,
		"appearance.links":                        LinkModes,
		"appearance.link_click":                   LinkClickModes,
		"appearance.link_hover":                   LinkHoverModes,
		"appearance.link_label":                   LinkLabelModes,
		"appearance.drop_preview":                 DropPreviewModes,
		"appearance.port_detect":                  PortDetectModes,
		"appearance.window_button_style":          WindowButtonStyles,
		"appearance.window_button_position":       WindowButtonPositions,
		"appearance.focus_follows_mouse_pause":    FocusFollowsMousePauseKeys,
		"appearance.kitty_placeholders":           KittyPlaceholderModes,
		"appearance.image_symbols":                ImageSymbolModes,
		"appearance.click_to_type":                ClickToTypeModes,
		"appearance.auto_enter_terminal_on_focus": AutoEnterTerminalModes,
		"appearance.motion":                       MotionLevels,
		"appearance.confirm_close":                ConfirmCloseLevels,
		"appearance.whichkey_position":            WhichKeyPositions,
		"appearance.window_title_position":        WindowTitlePositions,
		"appearance.window_title_style":           WindowTitleStyles,
		"appearance.window_title_align":           WindowTitleAligns,
		"appearance.cell_frames":                  CellFrameModes,
		"appearance.tiling_scheme":                TilingSchemes,
		"appearance.master_position":              MasterPositions,
		"appearance.theme_transition":             ThemeTransitions,
		"motion.workspace":                        WorkspaceTransitions,
		"motion.layout":                           MotionSwitches,
		"motion.zoom":                             MotionSwitches,
		"motion.overlays":                         MotionSwitches,
		"motion.sidebar":                          MotionSwitches,
		"motion.scroll":                           MotionSwitches,
		"motion.copy":                             MotionSwitches,
		"motion.confetti":                         MotionSwitches,
		"appearance.background":                   Backgrounds,
		"appearance.pane_background":              Backgrounds,
		"appearance.desktop_background":           Backgrounds,
		"appearance.window_chrome_background":     Backgrounds,
		"appearance.dock_background":              Backgrounds,
		"appearance.sidebar_position":             SidebarPositions,
		"appearance.dockbar_position":             DockbarPositions,
		"appearance.dock_prefix_indicator":        DockPrefixIndicators,
		"appearance.dock_mode_pill":               DockModePills,
		"appearance.window_mode_indicator":        WindowModeIndicators,
		"appearance.scrollbar.style":              ScrollbarStyles,
		"appearance.scrollbar.tint":               ScrollbarTints,
		"appearance.selection.flash_style":        CopyFlashStyles,
		"appearance.selection.multi_format":       MultiCopyFormats,
		"appearance.selection.copy_entry":         CopyEntries,
		"appearance.selection.osc52_write":        OSC52WriteModes,
		"appearance.sidebar.position":             SidebarPositions,
		"appearance.sidebar.background":           Backgrounds,
		"appearance.sidebar.folder_click":         SidebarFolderClicks,
		"appearance.sidebar.files_style":          SidebarFilesStyles,
		"appearance.sidebar.header_case":          RailHeaderCases,
		"appearance.sidebar.row_style":            RailRowStyles,
		"appearance.sidebar.header_style":         RailHeaderStyles,
		"appearance.sidebar.density":              RailDensities,
		"appearance.sidebar.file_delete":          SidebarFileDeletes,
		"appearance.sidebar.subagent_rows":        SidebarSubagentRowsValues,
		"appearance.sidebar.subagent_collapse":    SidebarSubagentCollapseValues,
		"startup.layout":                          LayoutModes,
		"agents.view_list":                        AgentsViewLists,
		"agents.map_layout":                       AgentsMapLayouts,
		"agents.mermaid":                          AgentsMermaids,
		"agents.askpass":                          AskpassModes,
		"agents.name_hint":                        NameHints,
		"agents.card_preview":                     CardPreviews,
		"daemon.window_size":                      WindowSizeModes,
		"daemon.keep_awake":                       KeepAwakeModes,
		"daemon.resume_agents":                    ResumeAgentsModes,
		"notifications.bell":                      BellModes,
		"notifications.style":                     NotificationStyles,
		"notifications.level":                     NotificationLevels,
		"notifications.agent.sound_mode":          AgentSoundModeNames,
		"tape.autorun":                            TapeAutorunModes,
		"screenshot.format":                       ScreenshotFormats,
		"screenshot.frame":                        ScreenshotFrames,
		"screenshot.controls":                     ScreenshotControlSet,
		"screensaver.effect":                      ScreensaverEffects,
		"spotlight.follow":                        SpotlightFollowModes,
		"spotlight.edge":                          SpotlightEdges,
		"pip.corner":                              PiPCorners,
		"style.preset":                            StylePresets,
		"style.border":                            StyleBorders,
		"style.selection":                         StyleSelections,
		"style.separators":                        StyleSeparators,
		"style.padding":                           StylePaddings,
		"style.keys":                              StyleKeys,
		"style.title":                             StyleTitles,
		"panes.navigator_layout":                  NavigatorLayouts,
		"shell.integration":                       ShellIntegrationModes,
		"review.focus":                            ReviewFocuses,
		"review.scope":                            ReviewScopes,
		"hosts.NAME.allow":                        LinkCapabilities,
		"hosts.NAME.allow_with_key":               LinkCapabilities,
		"agents.permissions.grants":               PaneGrantNames,
		"agents.recap.mode":                       RecapModes,
		"agents.mail.news":                        AgentNewsModes,
		"profile":                                 Profiles,
		"appearance.sidebar.custom.source":        SidebarCustomSources(),
		"tasks.stages":                            TaskStages,
	} {
		if got := get(path).accepted; !slices.Equal(got, want) {
			t.Errorf("%s: accepted is %q, the Go list is %q", path, got, want)
		}
	}
	for path, want := range map[string]string{
		"appearance.port_detect":              PortDetectOffer,
		"appearance.cell_frames":              CellFramesAll,
		"appearance.dock_mode_icon_window":    DockModeIconDefault,
		"appearance.dock_mode_icon_terminal":  DockModeIconDefault,
		"appearance.dock_mode_icon_tiling":    DockModeIconDefault,
		"keybindings.nest_exit_key":           DefaultNestExitKey,
		"hosts.NAME.allow":                    tomlList(DefaultLinkAllow),
		"hosts.NAME.hosted_grace":             goDuration(DefaultHostedGrace),
		"hosts.NAME.files_max_entries":        strconv.Itoa(DefaultFilesMaxEntries),
		"agents.silent_after":                 goDuration(DefaultSilentAfter),
		"agents.permissions.grants":           tomlList(DefaultStrictGrants),
		"agents.recap.mode":                   RecapToast,
		"agents.recap.away":                   goDuration(DefaultRecapAway),
		"agents.queue.max":                    strconv.Itoa(DefaultQueueMax),
		"agents.mail.news":                    AgentNewsParent,
		"agents.checkpoints.closed_days":      strconv.Itoa(DefaultCheckpointClosedDays),
		"agents.checkpoints.closed_limit":     strconv.Itoa(DefaultCheckpointClosedLimit),
		"agents.checkpoints.keep":             strconv.Itoa(DefaultCheckpointKeep),
		"agents.checkpoints.max_untracked_mb": strconv.Itoa(DefaultCheckpointMaxUntrackedMB),
		"notify.webpush.subject":              DefaultWebPushSubject,
		"profile":                             ProfileKeyboard,
		"dock.custom.NAME.max-width":          strconv.Itoa(DockCustomDefaultMaxWidth),
		"appearance.sidebar.custom.title":     SidebarCustomDefaultTitle,
		"appearance.sidebar.custom.source":    SidebarCustomSourceText,
		"appearance.sidebar.pane.title":       SidebarPaneDefaultTitle,
		"tasks.stages":                        tomlList(TaskStages),
	} {
		if got := get(path).def; got != want {
			t.Errorf("%s: default is %q, the Go value is %q", path, got, want)
		}
	}
	for path, want := range map[string]int{
		"appearance.master_ratio":              MasterRatioMin,
		"appearance.master_count":              MasterCountMin,
		"appearance.scroll_column_width":       ScrollColumnWidthMin,
		"appearance.zoom_size":                 ZoomSizeMin,
		"appearance.animation_speed":           AnimationSpeedMin,
		"appearance.theme_transition_duration": ThemeTransitionMsMin,
		"appearance.scroll_column_max":         ScrollColumnWidthMin,
		"appearance.niri_scroll_cells":         NiriScrollCellsMin,
		"appearance.prefix_repeat_time":        PrefixRepeatTimeMin,
		"appearance.selection.flash_ms":        CopyFlashMsMin,
		"appearance.sidebar.marquee_pause_ms":  MarqueePauseMSMin,
		"appearance.sidebar.marquee_step_ms":   MarqueeStepMSMin,
		"appearance.sidebar.git_refresh_ms":    SidebarGitRefreshMSMin,
		"notifications.rate_limit_ms":          NotifyRateLimitMSMin,
		"notifications.bell_rate_limit_ms":     BellRateLimitMSMin,
		"appearance.copy_search_max_matches":   SearchMaxMatchesMin,
		"appearance.multi_copy_dim":            MultiCopyDimMin,
		"appearance.idle_fps":                  IdleFPSMin,
		"appearance.whichkey_delay_ms":         WhichKeyDelayMSMin,
		"appearance.tooltip_delay_ms":          TooltipDelayMSMin,
		"appearance.zen_reveal_ms":             ZenRevealMSMin,
		"appearance.paste_preview_ms":          PastePreviewMSMin,
		"appearance.chord_timeout_ms":          ChordTimeoutMSMin,
		"mouse.double_click_ms":                MouseDoubleClickMin,
		"mouse.drag_threshold":                 MouseDragThresholdMin,
		"tape.banner_ms":                       TapeBannerMSMin,
		"tape.done_linger_ms":                  TapeDoneLingerMSMin,
		"dock.meter_interval_ms":               DockMeterIntervalMSMin,
		"debug.show_key_count":                 ShowKeyCountMin,
		"recording.fps":                        RecordingMinFPS,
		"screensaver.idle_minutes":             ScreensaverMinIdleMinutes,
		"spotlight.radius":                     SpotlightMinRadius,
		"spotlight.dim":                        SpotlightMinDim,
		"hints.dim":                            HintsMinDim,
	} {
		if got := get(path).min; got != want {
			t.Errorf("%s: min is %d, the Go value is %d", path, got, want)
		}
	}
	for path, want := range map[string]int{
		"appearance.modal_dim":                 ModalDimMax,
		"appearance.popup_dim":                 PopupDimMax,
		"appearance.max_fps":                   MaxFPSCap,
		"appearance.gap":                       PaneGapMax,
		"appearance.master_ratio":              MasterRatioMax,
		"appearance.master_count":              MasterCountMax,
		"appearance.scroll_column_width":       ScrollColumnWidthCeiling,
		"appearance.zoom_size":                 ZoomSizeMax,
		"appearance.zoom_peek_columns":         ZoomPeekColumnsMax,
		"appearance.animation_speed":           AnimationSpeedMax,
		"appearance.theme_transition_duration": ThemeTransitionMsMax,
		"appearance.workspace_transition_ms":   MotionMsMax,
		"motion.workspace_ms":                  MotionMsMax,
		"motion.layout_ms":                     MotionMsMax,
		"motion.zoom_ms":                       MotionMsMax,
		"motion.overlays_ms":                   MotionMsMax,
		"motion.scroll_ms":                     MotionMsMax,
		"appearance.scroll_column_max":         ScrollColumnWidthCeiling,
		"appearance.niri_scroll_cells":         NiriScrollCellsMax,
		"appearance.prefix_repeat_time":        PrefixRepeatTimeMax,
		"appearance.panel_padding":             chromekit.MaxPanelPadding,
		"appearance.dim_unfocused":             DimUnfocusedMax,
		"appearance.selection.flash_ms":        CopyFlashMsMax,
		"appearance.sidebar.marquee_pause_ms":  MarqueePauseMSMax,
		"appearance.sidebar.marquee_step_ms":   MarqueeStepMSMax,
		"appearance.sidebar.git_refresh_ms":    SidebarGitRefreshMSMax,
		"appearance.sidebar.subagent_max_rows": SidebarSubagentMaxRowsMax,
		"agents.reply_rows":                    ReplyRowsMax,
		"tasks.attachment_max_mib":             AttachmentMaxMiBMax,
		"tasks.attachments_per_card":           AttachmentsPerCardMax,
		"tasks.attachment_session_mib":         AttachmentSessionMiBMax,
		"notifications.duration":               NotificationDurationMax,
		"notifications.warning_duration":       NotificationDurationMax,
		"notifications.error_duration":         NotificationDurationMax,
		"notifications.rate_limit_ms":          NotifyRateLimitMSMax,
		"notifications.bell_rate_limit_ms":     BellRateLimitMSMax,
		"appearance.copy_search_max_matches":   SearchMaxMatchesMax,
		"appearance.multi_copy_dim":            MultiCopyDimMax,
		"appearance.idle_fps":                  IdleFPSMax,
		"appearance.whichkey_delay_ms":         WhichKeyDelayMSMax,
		"appearance.tooltip_delay_ms":          TooltipDelayMSMax,
		"appearance.zen_reveal_ms":             ZenRevealMSMax,
		"appearance.paste_preview_ms":          PastePreviewMSMax,
		"appearance.chord_timeout_ms":          ChordTimeoutMSMax,
		"mouse.double_click_ms":                MouseDoubleClickMax,
		"mouse.drag_threshold":                 MouseDragThresholdMax,
		"tape.banner_ms":                       TapeBannerMSMax,
		"tape.done_linger_ms":                  TapeDoneLingerMSMax,
		"dock.meter_interval_ms":               DockMeterIntervalMSMax,
		"debug.show_key_count":                 ShowKeyCountMax,
		"screenshot.padding":                   ScreenshotMaxPadding,
		"screenshot.radius":                    ScreenshotMaxRadius,
		"screenshot.scale":                     ScreenshotMaxScale,
		"recording.fps":                        RecordingMaxFPS,
		"screensaver.idle_minutes":             ScreensaverMaxIdleMinutes,
		"spotlight.radius":                     SpotlightMaxRadius,
		"spotlight.dim":                        SpotlightMaxDim,
		"hints.dim":                            HintsMaxDim,
	} {
		if got := get(path).max; got != want {
			t.Errorf("%s: max is %d, the Go value is %d", path, got, want)
		}
	}
	for path, want := range map[string]string{
		"dock.clock.format": "(empty means " + DefaultClockFormat + ")",
		"dock.session":      "(default " + DefaultDockSessionFormat + ")",
		"tasks.stages":      strings.Join(TaskStages, ", ") + ".",
	} {
		if got := get(path).desc; !strings.Contains(got, want) {
			t.Errorf("%s: the description %q does not say %q", path, got, want)
		}
	}
	if got := lookFileKeys()["dock.tabs.style"].Accepted; !slices.Equal(got, []string{"", DockTabStylePill, DockTabStyleFlat}) {
		t.Errorf("dock.tabs.style: accepted is %q", got)
	}
}
