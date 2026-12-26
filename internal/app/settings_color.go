package app

import (
	"image/color"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

type colorSetting struct {
	Path  string
	Label string
	Desc  string
	Unset string
}

const backgroundFollowsAll = "(all surfaces)"

var colorSettings = [...]colorSetting{
	{
		Path:  "appearance.border_focused_color",
		Label: "Focused border color",
		Desc:  "Colour of the focused pane's border",
		Unset: "(theme)",
	},
	{
		Path:  "appearance.border_focused_color_window",
		Label: "Window mode border",
		Desc:  "Colour of the focused pane's border in window mode",
		Unset: "(focused border)",
	},
	{
		Path:  "appearance.border_focused_color_terminal",
		Label: "Terminal mode border",
		Desc:  "Colour of the focused pane's border in terminal mode",
		Unset: "(focused border)",
	},
	{
		Path:  "appearance.border_unfocused_color",
		Label: "Unfocused border color",
		Desc:  "Colour of every unfocused pane's border",
		Unset: "(theme)",
	},
	{
		Path:  "appearance.chrome.accent",
		Label: "Chrome accent",
		Desc:  "The main chrome colour: the logo, the selected row and the window mode button",
		Unset: "(theme)",
	},
	{
		Path:  "appearance.chrome.accent_bright",
		Label: "Chrome bright accent",
		Desc:  "The second accent: the focused border in window mode",
		Unset: "(theme)",
	},
	{
		Path:  "appearance.chrome.success",
		Label: "Chrome success",
		Desc:  "The terminal mode button, the focused border in terminal mode and success notifications",
		Unset: "(theme)",
	},
	{
		Path:  "appearance.chrome.warning",
		Label: "Chrome warning",
		Desc:  "The copy mode button and warning notifications",
		Unset: "(theme)",
	},
	{
		Path:  "appearance.chrome.error",
		Label: "Chrome error",
		Desc:  "Error notifications and alert text",
		Unset: "(theme)",
	},
	{
		Path:  "appearance.chrome.info",
		Label: "Chrome info",
		Desc:  "Info notifications",
		Unset: "(theme)",
	},
	{
		Path:  "appearance.chrome.surface",
		Label: "Chrome surface",
		Desc:  "The fill of every dialog. The other ground steps follow it",
		Unset: "(theme)",
	},
	{
		Path:  "appearance.chrome.canvas",
		Label: "Chrome canvas",
		Desc:  "The darkest ground step",
		Unset: "(theme)",
	},
	{
		Path:  "appearance.chrome.panel",
		Label: "Chrome panel",
		Desc:  "The outer band of a dialog and the selected row",
		Unset: "(theme)",
	},
	{
		Path:  "appearance.chrome.card",
		Label: "Chrome card",
		Desc:  "Inset chips and input fields",
		Unset: "(theme)",
	},
	{
		Path:  "appearance.overlay_border_color",
		Label: "Overlay frame color",
		Desc:  "Colour of every overlay's frame: dialogs, framed panels and which-key",
		Unset: "(overlay's own)",
	},
	{
		Path:  "appearance.scrollbar.tint",
		Label: "Scrollbar tint",
		Desc:  "quiet: the pane's own ink, dimmed. border: the focused pane's accent. muted: one grey",
		Unset: "(quiet)",
	},
	{
		Path:  "appearance.background",
		Label: "All surfaces",
		Desc:  "Every surface below that is not set on its own. off: your terminal shows through. theme: the theme's background",
		Unset: "(off)",
	},
	{
		Path:  "appearance.pane_background",
		Label: "Pane background",
		Desc:  "Behind pane content. A colour a program chose wins",
		Unset: backgroundFollowsAll,
	},
	{
		Path:  "appearance.desktop_background",
		Label: "Desktop background",
		Desc:  "Behind and between panes: the gaps, the space around floating panes, an empty workspace",
		Unset: backgroundFollowsAll,
	},
	{
		Path:  "appearance.window_chrome_background",
		Label: "Window chrome background",
		Desc:  "Under pane borders and title bars. Their own colours are kept",
		Unset: backgroundFollowsAll,
	},
	{
		Path:  "appearance.dock_background",
		Label: "Dock background",
		Desc:  "Under the dock. Its pills and indicators keep their own colours",
		Unset: backgroundFollowsAll,
	},
	{
		Path:  "appearance.sidebar.background",
		Label: "Sidebar background",
		Desc:  "Under the rail. Its highlights keep their own colours",
		Unset: backgroundFollowsAll,
	},
	{
		Path:  "appearance.sidebar.cursor_background",
		Label: "Sidebar cursor",
		Desc:  "Background of the row under the cursor while the sidebar has the keyboard",
		Unset: "(theme)",
	},
	{
		Path:  "appearance.selection.bg",
		Label: "Selection",
		Desc:  "Background behind text selected in copy mode",
	},
	{
		Path:  "appearance.selection.fg",
		Label: "Selected text",
		Desc:  "Colour of selected text. Empty keeps the colour it already has.",
		Unset: "(keep)",
	},
	{
		Path:  "appearance.selection.search_bg",
		Label: "Search match",
		Desc:  "Background behind every match of a search",
	},
	{
		Path:  "appearance.selection.search_fg",
		Label: "Search match text",
		Desc:  "Colour of matched text. Empty keeps the colour it has.",
		Unset: "(keep)",
	},
	{
		Path:  "appearance.selection.match_bg",
		Label: "Current match",
		Desc:  "Background behind the one match the cursor is on",
	},
	{
		Path:  "appearance.selection.match_fg",
		Label: "Current match text",
		Desc:  "Colour of the match under the cursor. Empty keeps it.",
		Unset: "(keep)",
	},
	{
		Path:  "appearance.selection.cursor_bg",
		Label: "Copy mode cursor",
		Desc:  "Background of the block copy mode draws where its cursor is",
	},
	{
		Path:  "appearance.selection.cursor_fg",
		Label: "Copy mode cursor text",
		Desc:  "Colour under the copy mode cursor. Empty keeps it.",
		Unset: "(keep)",
	},
	{
		Path:  "appearance.selection.flash_color",
		Label: "Copy sweep",
		Desc:  "The light that crosses text you just copied",
	},
}

func (cs colorSetting) apply(m *OS, v string) {
	switch cs.Path {
	case "appearance.border_focused_color",
		"appearance.border_focused_color_window",
		"appearance.border_focused_color_terminal",
		"appearance.border_unfocused_color":
		m.applyBorderColors()
	case "appearance.chrome.accent",
		"appearance.chrome.accent_bright",
		"appearance.chrome.success",
		"appearance.chrome.warning",
		"appearance.chrome.error",
		"appearance.chrome.info",
		"appearance.chrome.surface",
		"appearance.chrome.canvas",
		"appearance.chrome.panel",
		"appearance.chrome.card":
		m.applyChromeColors()
	case "appearance.overlay_border_color":
		m.Settings.OverlayBorderColor = v
		m.MarkAllDirty()
	case "appearance.scrollbar.tint":
		m.Settings.ScrollbarTint = v
		m.MarkAllDirty()
	case "appearance.background":
		m.Settings.Background = v
		m.backgroundsChanged()
	case "appearance.pane_background":
		m.Settings.PaneBackground = v
		m.backgroundsChanged()
	case "appearance.desktop_background":
		m.Settings.DesktopBackground = v
		m.backgroundsChanged()
	case "appearance.window_chrome_background":
		m.Settings.WindowChromeBackground = v
		m.backgroundsChanged()
	case "appearance.dock_background":
		m.Settings.DockBackground = v
		m.backgroundsChanged()
	case "appearance.sidebar.background":
		m.Settings.SidebarBackground = v
		m.backgroundsChanged()
	case "appearance.sidebar.cursor_background":
		m.Settings.SidebarCursorBackground = v
		m.MarkAllDirty()
	case "appearance.selection.bg":
		m.Settings.SelectionBg = v
		m.MarkAllDirty()
	case "appearance.selection.fg":
		m.Settings.SelectionFg = v
		m.MarkAllDirty()
	case "appearance.selection.search_bg":
		m.Settings.SearchBg = v
		m.MarkAllDirty()
	case "appearance.selection.search_fg":
		m.Settings.SearchFg = v
		m.MarkAllDirty()
	case "appearance.selection.match_bg":
		m.Settings.MatchBg = v
		m.MarkAllDirty()
	case "appearance.selection.match_fg":
		m.Settings.MatchFg = v
		m.MarkAllDirty()
	case "appearance.selection.cursor_bg":
		m.Settings.CopyCursorBg = v
		m.MarkAllDirty()
	case "appearance.selection.cursor_fg":
		m.Settings.CopyCursorFg = v
		m.MarkAllDirty()
	case "appearance.selection.flash_color":
		m.Settings.CopyFlashColor = v
		m.MarkAllDirty()
	}
}

func (cs colorSetting) effective(ground color.Color, s *config.Settings) color.Color {
	switch cs.Path {
	case "appearance.border_focused_color", "appearance.border_focused_color_window":
		return theme.BorderFocusedWindow()
	case "appearance.border_focused_color_terminal":
		return theme.BorderFocusedTerminal()
	case "appearance.border_unfocused_color":
		return theme.BorderUnfocused()
	case "appearance.chrome.accent":
		return theme.UIPtr().Accent
	case "appearance.chrome.accent_bright":
		return theme.UIPtr().AccentBright
	case "appearance.chrome.success":
		return theme.UIPtr().Success
	case "appearance.chrome.warning":
		return theme.UIPtr().Warning
	case "appearance.chrome.error":
		return theme.UIPtr().Warn
	case "appearance.chrome.info":
		return theme.UIPtr().Info
	case "appearance.chrome.surface":
		return theme.UIPtr().Surface
	case "appearance.chrome.canvas":
		return theme.UIPtr().Canvas
	case "appearance.chrome.panel":
		return theme.UIPtr().Panel
	case "appearance.chrome.card":
		return theme.UIPtr().Card
	case "appearance.overlay_border_color":
		if c := theme.ConfigColor(s.OverlayBorderColor); !isNilColor(c) {
			return c
		}
		if s.PaneOverlays {
			return theme.BorderFocusedWindow()
		}
		return theme.UIPtr().FgMute
	case "appearance.scrollbar.tint":
		return scrollbarTintColor(ground, s)
	case "appearance.background":
		return backgroundEffective(s.AllBackgroundResolved(), ground)
	case "appearance.pane_background":
		return backgroundEffective(s.PaneBackgroundResolved(), ground)
	case "appearance.desktop_background":
		return backgroundEffective(s.DesktopBackgroundResolved(), ground)
	case "appearance.window_chrome_background":
		return backgroundEffective(s.WindowChromeBackgroundResolved(), ground)
	case "appearance.dock_background":
		return backgroundEffective(s.DockBackgroundResolved(), ground)
	case "appearance.sidebar.background":
		return backgroundEffective(s.SidebarBackgroundResolved(), ground)
	case "appearance.sidebar.cursor_background":
		pal := theme.GroundUIPtr()
		if c := railCursorBg(s.SidebarCursorBackground, pal); c != nil {
			return c
		}
		return pal.Surface
	case "appearance.selection.bg":
		return configInk(s.SelectionBg)
	case "appearance.selection.fg":
		return selectionInk(s.SelectionFg, ground)
	case "appearance.selection.search_bg":
		return configInk(s.SearchBg)
	case "appearance.selection.search_fg":
		return selectionInk(s.SearchFg, ground)
	case "appearance.selection.match_bg":
		return configInk(s.MatchBg)
	case "appearance.selection.match_fg":
		return selectionInk(s.MatchFg, ground)
	case "appearance.selection.cursor_bg":
		return configInk(s.CopyCursorBg)
	case "appearance.selection.cursor_fg":
		return selectionInk(s.CopyCursorFg, ground)
	case "appearance.selection.flash_color":
		return configInk(s.CopyFlashColor)
	}
	return lipgloss.NoColor{}
}

func (cs colorSetting) namedColor(keyword string, ground color.Color) (color.Color, bool) {
	switch cs.Path {
	case "appearance.scrollbar.tint":
		return scrollbarTintKeywordColor(keyword, ground), true
	case "appearance.background",
		"appearance.pane_background",
		"appearance.desktop_background",
		"appearance.window_chrome_background",
		"appearance.dock_background",
		"appearance.sidebar.background":
		return backgroundKeywordColor(keyword, ground), true
	}
	return nil, false
}

func backgroundEffective(v string, ground color.Color) color.Color {
	if c := theme.ConfigColor(v); c != nil {
		return c
	}
	return backgroundKeywordColor(v, ground)
}

func selectionInk(v string, ground color.Color) color.Color {
	if v == "" {
		return ground
	}
	return configInk(v)
}

func configInk(v string) color.Color {
	if c := theme.ConfigColor(v); c != nil {
		return c
	}
	return lipgloss.NoColor{}
}

func scrollbarTintColor(ground color.Color, s *config.Settings) color.Color {
	if v, ok := s.ScrollbarTintColor(); ok {
		if c := theme.ConfigColor(v); c != nil {
			return c
		}
	}
	return scrollbarTintKeywordColor(s.ScrollbarTintResolved(), ground)
}

func scrollbarTintKeywordColor(keyword string, ground color.Color) color.Color {
	switch keyword {
	case config.ScrollbarTintMuted:
		return theme.BorderUnfocused()
	case config.ScrollbarTintBorder:
		return theme.BorderFocusedWindow()
	default:
		return scrollbarQuietInk(ground, scrollbarQuietThumbContrast)
	}
}

func backgroundKeywordColor(keyword string, ground color.Color) color.Color {
	if keyword == config.BackgroundTheme && theme.CurrentThemeID() != "" {
		return theme.TerminalBg()
	}
	return ground
}

func lookupColorSetting(path string) (colorSetting, bool) {
	for _, cs := range colorSettings {
		if cs.Path == path {
			return cs, true
		}
	}
	return colorSetting{}, false
}

func (cs colorSetting) value(m *OS) string {
	if m.UserConfig == nil {
		return ""
	}
	v, _ := config.GetOptionValue(m.UserConfig, cs.Path)
	return v
}

func (cs colorSetting) named() []string {
	opt, ok := config.LookupOption(cs.Path)
	if !ok {
		return nil
	}
	return opt.Accepted
}

func (cs colorSetting) label(v string) string {
	if v == "" {
		return cs.Unset
	}
	return v
}

func (m *OS) setColorOption(path, value string) tea.Cmd {
	cs, ok := lookupColorSetting(path)
	if !ok {
		return nil
	}
	if m.UserConfig != nil {
		if err := config.SetOptionValue(m.UserConfig, path, value); err != nil {
			m.ShowNotification(err.Error(), "error", m.Settings.NotificationDuration)
			return nil
		}
	}
	cs.apply(m, value)
	return m.persistSettings()
}

func colorSettingItem(path string) settingItem {
	setting, ok := lookupColorSetting(path)
	if !ok {
		return settingItem{Label: path, Desc: "no colour setting at this path", Control: controlColor}
	}
	return settingItem{
		Label:    setting.Label,
		Desc:     setting.Desc,
		Control:  controlColor,
		Unset:    setting.Unset,
		value:    func(m *OS) string { return setting.label(setting.value(m)) },
		swatch:   func(ground color.Color, s *config.Settings) color.Color { return setting.effective(ground, s) },
		activate: func(m *OS) tea.Cmd { m.OpenColorSetting(setting.Path); return nil },
	}
}

func colorSwatch(c, ground color.Color) string {
	return overlay.PlainText(accentPaint(c), "  ")
}
