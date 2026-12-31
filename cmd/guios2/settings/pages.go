package settings

import (
	"slices"
	"strconv"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/dialog"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/menus"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

var pages = []page{
	{id: "general", title: locales.PageGeneral, sub: "How sessions start, and how guios starts.", icon: icon("settings"), groups: general},
	{id: "appearance", title: locales.PageAppearance, sub: "How guios looks. Terminal colours come from the theme.", icon: icon("layers"), groups: appearance},
	{id: "terminal", title: locales.PageTerminal, sub: "The text, the cursor and the input of the terminal panes.", icon: icon("terminal"), groups: terminal},
	{id: "keys", title: locales.PageKeyboard, sub: "The shortcuts of the window and the keys of tuios. Click a key to change it.", icon: icon("keyboard"), groups: keys},
	{id: "agents", title: locales.PageAgents, sub: "How guios works with the coding agents in your sessions.", icon: icon("message-square"), groups: agents},
	{id: "machines", title: func() string { return "Machines" }, sub: "The other machines that the tuios daemon links over ssh.", icon: icon("server"), groups: machines},
	{id: "shell", title: locales.PageShell, sub: "The shell, the history and the environment of new panes.", icon: icon("square-terminal"), groups: shellPage},
	{id: "notifications", title: locales.PageNotifications, sub: "When and how guios tells you about a session.", icon: icon("bell"), groups: notifications},
	{id: "git", title: locales.SetGit, sub: "Branches, changes and worktrees of the repositories that sessions use.", icon: icon("folder"), groups: git},
	{id: "advanced", title: locales.PageAdvanced, sub: "The config file, the tuios daemon and the data of guios.", icon: icon("ellipsis"), groups: advanced},
}

func general(w *Window) []group {
	sessions := []row{
		{label: locales.SetNewSessionsStartIn(), control: choose(w, locales.SetNewSessionsStartIn(), func(s *settings.Settings) *string { return &s.NewSessionDir },
			func() []opt[string] {
				return opts([]string{"current", "project", "home"}, locales.SetDirCurrent(), locales.SetDirProject(), locales.SetDirHome())
			})},
		{label: locales.SetSessionName(), detail: locales.SetSessionNameDetail(), control: choose(w, locales.SetSessionName(), func(s *settings.Settings) *string { return &s.SessionName },
			func() []opt[string] {
				return opts([]string{proto.NameFocused, proto.NameLead, proto.NameFolder}, locales.SetNameFocused(), locales.SetNameLead(), locales.SetNameFolder())
			})},
		{label: locales.SetSidebarRows(), detail: locales.SetSidebarRowsDetail(), control: segments(w, locales.SetSidebarRows(), func(s *settings.Settings) *string { return &s.SidebarRows },
			[]string{"detailed", "compact"}, locales.SetRowsDetailed(), locales.SetRowsCompact())},
		{label: locales.SetFocusFollowsMouse(), detail: locales.SetFocusFollowsMouseDetail(), control: toggle(w, locales.SetFocusFollowsMouse(), func(s *settings.Settings) *bool { return &s.FocusFollowsMouse })},
		{label: locales.SetAskBeforeClosing(), detail: locales.SetAskBeforeClosingDetail(), control: toggle(w, locales.SetAskBeforeClosing(), func(s *settings.Settings) *bool { return &s.ConfirmClose })},
		{label: locales.SetSessionHistory(), detail: locales.SetSessionHistoryDetail(), control: toggle(w, locales.SetSessionHistory(), func(s *settings.Settings) *bool { return &s.SessionHistory })},
	}
	sessions = append(sessions,
		row{label: locales.SetKeepHistory(), detail: locales.SetKeepHistoryDetail(), words: "scrollback restart", control: confToggle(w, locales.SetKeepHistory(),
			func(c *config.UserConfig) bool {
				return c == nil || c.Daemon.PersistScrollback == nil || *c.Daemon.PersistScrollback
			},
			func(c *config.UserConfig, on bool) { c.Daemon.PersistScrollback = &on })},
		row{label: locales.SetResumeAgents(), detail: locales.SetResumeAgentsDetail(), control: confChoose(w, locales.SetResumeAgents(),
			func(c *config.UserConfig) string {
				if c != nil && (c.Daemon.ResumeAgents == "auto" || c.Daemon.ResumeAgents == "off") {
					return c.Daemon.ResumeAgents
				}
				return "ask"
			},
			func(c *config.UserConfig, v string) { c.Daemon.ResumeAgents = v },
			func() []opt[string] {
				return opts([]string{"ask", "auto", "off"}, locales.SetResumeAsk(), locales.SetResumeAuto(), locales.SetResumeOff())
			})})
	startup := []row{{label: locales.SetOpenAtLogin(), control: w.loginSwitch}}
	if w.d.KeepAwakeSupported != nil && w.d.KeepAwakeSupported() {
		startup = append(startup, row{
			label:   locales.KeepAwakeTitle(),
			detail:  locales.KeepAwakeDetail(),
			words:   "keep awake sleep suspend caffeinate power inhibit",
			control: w.keepAwakeControl,
		})
	}
	if w.isMac() {
		startup = append(startup, row{label: locales.SetAppIcon(), detail: locales.SetAppIconDetail(), control: choose(w, locales.SetAppIcon(), func(s *settings.Settings) *string { return &s.AppIcon },
			func() []opt[string] {
				return opts(settings.AppIcons, locales.SetAppIconBoth(), locales.SetAppIconDock(), locales.SetAppIconMenuBar())
			})})
	}
	return []group{{title: locales.SetSessions(), rows: sessions}, {title: locales.SetStartup(), rows: startup}}
}

func (w *Window) keepAwakeControl() {
	values := []string{config.KeepAwakeOff, config.KeepAwakeAgents, config.KeepAwakeOn, config.KeepAwakeBusy}
	cur := config.KeepAwakeOff
	if w.d.KeepAwakeMode != nil {
		if m := w.d.KeepAwakeMode(); m != "" {
			cur = m
		}
	}
	idx := ui.NewSignal(max(slices.Index(values, cur), 0))
	initial := true
	ui.Watch(idx.Get, func(i, old int) {
		if initial {
			initial = false
			return
		}
		if i == old || i < 0 || i >= len(values) || w.d.SetKeepAwake == nil {
			return
		}
		w.d.SetKeepAwake(values[i])
	})
	ui.Segmented(idx, locales.KeepAwakeOff(), locales.KeepAwakeAgents(), locales.KeepAwakeOn(), "While panes work").Label(locales.KeepAwakeTitle())
}

func (w *Window) loginSwitch() {
	on := ui.NewSignal(w.d.AtLogin())
	ui.Watch(on.Get, func(v, _ bool) {
		if v == w.d.AtLogin() {
			return
		}
		if err := w.d.SetAtLogin(v); err != nil {
			w.d.Notify(locales.SetLoginFailed(err.Error()))
			on.Set(!v)
		}
	})
	ui.Switch(on, "").Label(locales.SetOpenAtLogin())
}

func appearance(w *Window) []group {
	return []group{
		{title: locales.SetBackground(), words: "colours colors dark light", head: w.themeCards},
		{title: "Accent", words: "colour color focus selection button", head: w.accentDots},
		{title: locales.ThemeEditTitle(), words: "colours colors palette", rows: []row{
			{label: locales.SetDarkWindows(), control: button(locales.ThemeEdit(), func() { w.EditTheme(true) })},
			{label: locales.SetLightWindows(), control: button(locales.ThemeEdit(), func() { w.EditTheme(false) })},
		}},
		{rows: []row{
			{label: locales.SetAppearance(), words: "mode", control: segments(w, locales.SetAppearance(), func(s *settings.Settings) *string { return &s.Appearance },
				[]string{"system", "light", "dark"}, locales.SetThemeSystem(), locales.SetThemeLight(), locales.SetThemeDark())},
			{label: locales.SetLanguage(), control: choose(w, locales.SetLanguage(), func(s *settings.Settings) *string { return &s.Language }, languages)},
			{label: locales.SetTranslucent(), detail: locales.SetTranslucentDetail(), control: toggle(w, locales.SetTranslucent(), func(s *settings.Settings) *bool { return &s.Vibrancy })},
			{label: locales.SetDimUnfocused(), detail: locales.SetDimUnfocusedDetail(), control: toggle(w, locales.SetDimUnfocused(), func(s *settings.Settings) *bool { return &s.DimUnfocused })},
		}},
		{title: locales.SetSaverGroup(), detail: locales.SetSaverGroupDetail(), rows: []row{
			{label: locales.SetSaverOn(), control: confToggle(w, locales.SetSaverOn(),
				func(c *config.UserConfig) bool { return c != nil && c.Screensaver.IsEnabled() },
				func(c *config.UserConfig, on bool) { c.Screensaver.Enabled = &on })},
			{label: locales.SetSaverIdle(), control: confChoose(w, locales.SetSaverIdle(),
				func(c *config.UserConfig) int {
					if c == nil {
						return 0
					}
					return c.Screensaver.IdleDelayMinutes()
				},
				func(c *config.UserConfig, n int) { c.Screensaver.IdleMinutes = n }, saverMinutes)},
			{label: locales.SetSaverEffect(), control: confChoose(w, locales.SetSaverEffect(),
				func(c *config.UserConfig) string {
					if c == nil {
						return config.ScreensaverRandomEffect
					}
					return c.Screensaver.EffectName()
				},
				func(c *config.UserConfig, v string) { c.Screensaver.Effect = v }, saverEffects)},
			{label: locales.SetSaverBusy(), detail: locales.SetSaverBusyDetail(), control: confToggle(w, locales.SetSaverBusy(),
				func(c *config.UserConfig) bool { return c != nil && c.Screensaver.RunsWhileBusy() },
				func(c *config.UserConfig, on bool) { c.Screensaver.WhileBusy = &on })},
		}},
		{title: locales.SetShowKeysGroup(), detail: locales.SetShowKeysGroupDetail(), words: "keycast recording", rows: []row{
			{label: locales.SetShowKeys(), control: confToggle(w, locales.SetShowKeys(),
				func(c *config.UserConfig) bool { return c != nil && c.Debug.ShowKeyEvents },
				func(c *config.UserConfig, on bool) { c.Debug.ShowKeyEvents = on })},
			{label: locales.SetShowKeyCount(), control: confChoose(w, locales.SetShowKeyCount(),
				func(c *config.UserConfig) int {
					if c == nil || c.Debug.ShowKeyCount == 0 {
						return 5
					}
					return c.Debug.ShowKeyCount
				},
				func(c *config.UserConfig, n int) { c.Debug.ShowKeyCount = n }, keyCounts)},
		}},
	}
}

func saverMinutes() []opt[int] {
	var out []opt[int]
	for _, n := range []int{1, 2, 5, 10, 15, 30, 60} {
		out = append(out, opt[int]{n, locales.SetSaverIdleMinutes(n)})
	}
	return out
}

func saverEffects() []opt[string] {
	var out []opt[string]
	for _, e := range config.ScreensaverEffects {
		label := e
		if e == config.ScreensaverRandomEffect {
			label = locales.SetSaverEffectRandom()
		}
		out = append(out, opt[string]{e, label})
	}
	return out
}

func keyCounts() []opt[int] {
	var out []opt[int]
	for _, n := range []int{3, 5, 8, 12, 20} {
		out = append(out, opt[int]{n, strconv.Itoa(n)})
	}
	return out
}

var languageNames = map[string]string{"en": "English", "ja": "日本語", "zh-Hans": "简体中文"}

func languages() []opt[string] {
	out := []opt[string]{{"system", locales.SetLanguageSystem()}}
	for _, l := range settings.Languages {
		out = append(out, opt[string]{l, languageNames[l]})
	}
	return out
}

func terminal(w *Window) []group {
	text := []row{
		{label: locales.SetFont(), detail: locales.SetFontDetail(), words: "family monospace", control: choose(w, locales.SetFont(), func(s *settings.Settings) *string { return &s.FontFamily }, w.fonts)},
		{label: locales.SetSize(), words: "font", control: choose(w, locales.SetSize(), func(s *settings.Settings) *float32 { return &s.FontSize }, w.sizes)},
		{label: locales.SetLineHeight(), detail: locales.SetLineHeightDetail(), control: slide(w, locales.SetLineHeight(), func(s *settings.Settings) *float32 { return &s.LineHeight },
			1, 2, 0.05, func(v float32) string { return strconv.FormatFloat(float64(v), 'f', 2, 32) + "×" })},
		{label: locales.SetWeight(), words: "font bold", control: choose(w, locales.SetWeight(), func(s *settings.Settings) *int { return &s.FontWeight }, weights)},
		{label: "Tab width", detail: "Columns per tab in preview and editor.", words: "tab indent spaces", control: choose(w, "Tab width", func(s *settings.Settings) *int { return &s.TabWidth }, func() []opt[int] { return []opt[int]{{2, "2"}, {4, "4"}, {8, "8"}} })},
		{label: locales.SetLigatures(), detail: locales.SetLigaturesDetail(), control: toggle(w, locales.SetLigatures(), func(s *settings.Settings) *bool { return &s.Ligatures })},
		{label: locales.SetThicken(), detail: locales.SetThickenDetail(), control: toggle(w, locales.SetThicken(), func(s *settings.Settings) *bool { return &s.Thicken })},
	}
	cursor := []row{
		{label: locales.SetShape(), detail: locales.SetShapeDetail(), control: segments(w, locales.SetShape(), func(s *settings.Settings) *string { return &s.Cursor },
			[]string{"block", "bar", "underline"}, locales.SetCursorBlock(), locales.SetCursorBar(), locales.SetCursorUnderline())},
		{label: locales.SetBlink(), control: toggle(w, locales.SetBlink(), func(s *settings.Settings) *bool { return &s.CursorBlink })},
	}
	var input []row
	if w.isMac() {
		input = append(input, row{label: locales.SetOptionMeta(), detail: locales.SetOptionMetaDetail(), control: toggle(w, locales.SetOptionMeta(), func(s *settings.Settings) *bool { return &s.OptionAsAlt })})
	}
	input = append(input,
		row{label: locales.SetCopyOnSelect(), detail: locales.SetCopyOnSelectDetail(), control: toggle(w, locales.SetCopyOnSelect(), func(s *settings.Settings) *bool { return &s.CopyOnSelect })},
		row{label: locales.SetRightClick(), control: choose(w, locales.SetRightClick(), func(s *settings.Settings) *string { return &s.RightClick }, func() []opt[string] {
			return opts([]string{"menu", "paste", "copyOrPaste"}, locales.SetRightClickMenu(), locales.SetRightClickPaste(), locales.SetRightClickCopyOrPaste())
		})},
		row{label: locales.SetClipboardRead(), detail: locales.SetClipboardReadDetail(), words: "osc 52", control: choose(w, locales.SetClipboardRead(), func(s *settings.Settings) *string { return &s.Clipboard }, func() []opt[string] {
			return opts([]string{"ask", "allow", "deny"}, locales.SetAsk(), locales.SetAllow(), locales.SetDeny())
		})},
	)
	scrolling := []row{
		{label: locales.SetWheelScroll(), detail: locales.SetWheelScrollDetail(), words: "mouse", control: choose(w, locales.SetWheelScroll(), func(s *settings.Settings) *float32 { return &s.ScrollDiscrete }, wheelRows)},
		{label: locales.SetTrackpadScroll(), detail: locales.SetTrackpadScrollDetail(), control: slide(w, locales.SetTrackpadScroll(), func(s *settings.Settings) *float32 { return &s.ScrollPrecision },
			0.25, 4, 0.25, func(v float32) string { return num(v) + "×" })},
	}
	return []group{
		{title: locales.SetText(), rows: text},
		{title: locales.SetCursor(), rows: cursor},
		{title: locales.SetInput(), rows: input},
		{title: locales.SetScrolling(), rows: scrolling},
	}
}

// Font is the font guios carries, which a FontFamily of "" names.
const Font = "JetBrains Mono"

func (w *Window) fonts() []opt[string] {
	out := []opt[string]{{"", Font}, {"monospace", locales.SetFontSystem()}}
	seen := map[string]bool{"": true, "monospace": true, Font: true}
	add := func(name string) {
		if name != "" && !seen[name] {
			seen[name] = true
			out = append(out, opt[string]{name, name})
		}
	}
	add(w.d.Settings.Peek().FontFamily)
	for _, f := range ui.FontFamilies() {
		if f.Monospaced {
			add(f.Name)
		}
	}
	return out
}

func (w *Window) sizes() []opt[float32] {
	sizes := []float32{10, 11, 12, 13, 14, 15, 16, 18, 20, 22, 24, 28}
	if cur := w.d.Settings.Peek().FontSize; !slices.Contains(sizes, cur) {
		sizes = append(sizes, cur)
		slices.Sort(sizes)
	}
	out := make([]opt[float32], len(sizes))
	for i, v := range sizes {
		out[i] = opt[float32]{v, num(v)}
	}
	return out
}

func weights() []opt[int] {
	return []opt[int]{{300, locales.SetWeightLight()}, {400, locales.SetWeightRegular()}, {500, locales.SetWeightMedium()}, {600, locales.SetWeightSemibold()}}
}

func wheelRows() []opt[float32] {
	var out []opt[float32]
	for _, n := range []int{1, 2, 3, 4, 5, 8} {
		out = append(out, opt[float32]{float32(n), locales.SetScrollRows(n)})
	}
	return out
}

func notifications(w *Window) []group {
	when := []row{
		{label: locales.SetNotifyWaiting(), detail: locales.SetNotifyWaitingDetail(), control: toggle(w, locales.SetNotifyWaiting(), func(s *settings.Settings) *bool { return &s.NotifyWaiting })},
		{label: locales.SetNotifyDone(), detail: locales.SetNotifyDoneDetail(), control: toggle(w, locales.SetNotifyDone(), func(s *settings.Settings) *bool { return &s.NotifyDone })},
		{label: locales.SetNotifyFailed(), detail: locales.SetNotifyFailedDetail(), control: toggle(w, locales.SetNotifyFailed(), func(s *settings.Settings) *bool { return &s.NotifyFailed })},
	}
	how := []row{{label: locales.SetPlaySound(), control: toggle(w, locales.SetPlaySound(), func(s *settings.Settings) *bool { return &s.NotifySound })}}
	if w.isMac() {
		how = append(how,
			row{label: locales.SetDockBadge(), detail: locales.SetDockBadgeDetail(), control: toggle(w, locales.SetDockBadge(), func(s *settings.Settings) *bool { return &s.DockBadge })},
			row{label: locales.SetDockBounce(), detail: locales.SetDockBounceDetail(), control: toggle(w, locales.SetDockBounce(), func(s *settings.Settings) *bool { return &s.BounceDock })})
	}
	how = append(how, row{label: locales.SetTrayCounts(), detail: locales.SetTrayCountsDetail(), control: toggle(w, locales.SetTrayCounts(), func(s *settings.Settings) *bool { return &s.TrayCounts })})
	return []group{{title: locales.SetNotifyWhen(), rows: when}, {title: locales.SetHow(), rows: how}}
}

func git(w *Window) []group {
	return []group{{title: locales.SetGit(), detail: locales.SetGitDetail(), rows: []row{
		{label: locales.SetGitStatus(), detail: locales.SetGitStatusDetail(), control: toggle(w, locales.SetGitStatus(), func(s *settings.Settings) *bool { return &s.GitStatus })},
		{label: locales.SetDiffLayout(), detail: locales.SetDiffLayoutDetail(), control: choose(w, locales.SetDiffLayout(), func(s *settings.Settings) *string { return &s.DiffLayout }, func() []opt[string] {
			return opts([]string{"auto", "unified", "split"}, locales.SetDiffAuto(), locales.ChangesUnified(), locales.ChangesSplit())
		})},
		{label: "New worktrees branch from", words: "worktree base", control: choose(w, "New worktrees branch from", func(s *settings.Settings) *string { return &s.WorktreeBase }, func() []opt[string] {
			return opts([]string{"default", "current"}, "The default branch", "The branch you are on")
		})},
	}}}
}

func advanced(w *Window) []group {
	fm := menus.FileManager()
	conf := settings.Path()
	log := session.DefaultDaemonLogPath()
	restart := w.askRestart
	if w.d.RestartDaemon == nil {
		restart = nil
	}
	return []group{
		{title: locales.SetConfiguration(), detail: locales.SetConfigurationDetail(), rows: []row{
			{label: locales.SetConfigFile(), detail: proto.ShortDir(conf), mono: true, control: func() {
				button(locales.CommonShowIn(fm), func() { w.ensureConfig(); w.d.Reveal(conf) })()
				button(locales.CommonOpen(), func() { w.ensureConfig(); w.open(conf) })()
			}},
		}},
		{title: locales.SetBackgroundService(), detail: locales.SetBackgroundServiceDetail(), words: "daemon service", rows: []row{
			{label: locales.SetDaemonStatus(), detail: w.Service(), control: func() {
				if restart != nil {
					button(locales.CommonRestart(), restart)()
				}
			}},
			{label: locales.SetLog(), detail: proto.ShortDir(log), mono: true, control: button(locales.CommonShow(), func() { w.d.Reveal(log) })},
		}},
		{title: locales.SetData(), detail: locales.SetDataDetail(), rows: []row{
			{label: locales.SetFolder(), detail: proto.ShortDir(proto.Dir()), mono: true, control: button(locales.CommonShowIn(fm), func() { w.open(proto.Dir()) })},
			{label: locales.SetReset(), detail: locales.SetResetDetail(), control: button(locales.SetResetButton(), w.askReset)},
		}},
	}
}

func (w *Window) open(path string) {
	if err := w.d.Open(path); err != nil {
		w.d.Notify(err.Error())
	}
}

func (w *Window) ensureConfig() {
	if !exists(settings.Path()) {
		w.save(w.d.Settings.Peek())
	}
}

func (w *Window) askRestart() {
	w.asker.Ask(dialog.Ask{
		Icon: dialog.IconWarn, Title: locales.ConfirmRestartServiceTitle(), Detail: locales.RestartServiceDetail(),
		Action: locales.CommonRestart(), Destroy: true,
		Run: func() {
			if err := w.d.RestartDaemon(); err != nil {
				w.d.Notify(err.Error())
			}
			w.refreshService()
		},
	})
}

func (w *Window) askReset() {
	w.asker.Ask(dialog.Ask{
		Icon: dialog.IconWarn, Title: locales.SetResetTitle(), Detail: locales.SetResetConfirmDetail(),
		Action: locales.SetResetAction(), Destroy: true,
		Run: func() {
			w.update(func(s *settings.Settings) {
				hosts := s.Hosts
				*s = settings.Default()
				s.Hosts = hosts
			})
		},
	})
}
