package main

import (
	"runtime"
	"strings"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

type searchEntry struct {
	page, label, words string
}

func settingsIndex() []searchEntry {
	entries := []searchEntry{
		{"general", locales.SetNewSessionsStartIn(), "new-session-directory folder current project home tab"},
		{"general", locales.SetSessionName(), "session-name title sidebar focused lead folder pane"},
		{"general", locales.SetSidebarRows(), "sidebar-rows compact detailed status message branch two lines"},
		{"general", locales.SetDockCells(), "dock-cells dock components custom status bar command cell sidebar"},
		{"general", locales.SetFocusFollowsMouse(), "focus-follows-mouse hover pointer niri hyprland sloppy"},
		{"general", locales.SetAskBeforeClosing(), "confirm-close quit kill"},
		{"general", locales.SetKeepHistory(), "persist_scrollback history scrollback reboot restore persist"},
		{"general", locales.SetResumeAgents(), "resume_agents claude codex pi opencode conversation restore reboot"},
		{"general", locales.KeepAwakeTitle(), "keep_awake sleep suspend caffeinate power inhibit agents"},
		{"general", locales.SetSessionHistory(), "session-history ended sessions archived resume claude codex conversation"},
		{"general", locales.SetGitStatus(), "git-status branch changes diff repository worktree"},
		{"general", locales.SetDiffLayout(), "diff-layout diff unified split side by side changes"},
		{"general", locales.SetOpenAtLogin(), "startup launch login items"},
		{"general", locales.SetVersion(), "updates check for updates software update about"},
		{"general", locales.SetAutoCheck(), "updates automatic background daily"},
		{"general", locales.SetAutoInstall(), "updates automatic install download"},

		{"appearance", locales.SetAppearance(), "window-theme dark light mode system"},
		{"appearance", locales.SetLanguage(), "language locale translation chinese english 语言 中文"},
		{"appearance", locales.SetTranslucent(), "window-translucent vibrancy blur material transparency"},
		{"appearance", locales.SetSaverOn(), "screensaver screen saver idle effect animation tuiffects"},
		{"appearance", locales.SetSaverEffect(), "screensaver effect random matrix rain"},
		{"appearance", locales.SetShowKeys(), "show_key_events showkeys keycast screencast recording keys pressed"},
		{"appearance", locales.SetShowKeyCount(), "show_key_count showkeys keycast count"},
		{"appearance", locales.SetBackground(), "theme background wash colors terminal petal mist meadow dusk tide apricot aurora dune paper plain gradient color"},

		{"terminal", locales.SetFont(), "font-family typeface jetbrains mono nerd"},
		{"terminal", locales.SetSize(), "font-size zoom bigger smaller text"},
		{"terminal", locales.SetLineHeight(), "line-height spacing leading cell"},
		{"terminal", locales.SetWeight(), "font-weight bold light"},
		{"terminal", locales.SetLigatures(), "font-ligatures calt arrows"},
		{"terminal", locales.SetThicken(), "font-thicken stroke smoothing"},
		{"appearance", locales.SetLightWindows(), "theme colors color scheme ghostty palette terminal"},
		{"appearance", locales.SetDarkWindows(), "theme colors color scheme ghostty palette terminal"},
		{"terminal", locales.SetDimUnfocused(), "dim-unfocused-terminals panes fade inactive split opacity veil blur"},
		{"terminal", locales.SetShape(), "cursor-style cursor block bar underline caret"},
		{"terminal", locales.SetBlink(), "cursor-style-blink cursor caret"},
		{"terminal", locales.SetOptionMeta(), "macos-option-as-alt alt meta emacs readline keyboard"},
		{"terminal", locales.SetCopyOnSelect(), "copy-on-select clipboard selection"},
		{"terminal", locales.SetMultiCopyFormat(), "multi_format multi copy multifocus markdown json plain selection"},
		{"terminal", locales.SetRightClick(), "right-click-action context menu paste mouse"},
		{"terminal", locales.SetClipboardRead(), "clipboard-read osc 52 paste privacy"},
		{"terminal", locales.SetWheelScroll(), "mouse-scroll-multiplier discrete scroll speed wheel notch rows"},
		{"terminal", locales.SetTrackpadScroll(), "mouse-scroll-multiplier precision scroll speed trackpad touchpad"},

		{"shell", locales.SetShell(), "command fish zsh bash login"},
		{"shell", locales.SetScrollback(), "scrollback-limit history buffer lines memory"},
		{"shell", locales.SetEnvironment(), "env variables path"},

		{"browser", locales.SetBlockAds(), "browser-block-ads browser-filter-list ad blocker adblock trackers filter lists easylist easyprivacy peter lowe fanboy cookie annoyances social china privacy web"},

		{"notifications", locales.SetNotifyWaiting(), "notify-on-waiting attention blocked permission"},
		{"notifications", locales.SetNotifyDone(), "notify-on-done done complete"},
		{"notifications", locales.SetNotifyFailed(), "notify-on-error error"},
		{"notifications", locales.SetPlaySound(), "notify-sound audio"},

		{"agents", locales.SetCliRow(), "cli command line tool install path"},
		{"agents", "Claude Code", "skill agents install"},
		{"agents", "Codex, OpenCode, Pi", "skill agents install"},
		{"agents", locales.SetProgramStatus(), "osc 7501 report progress"},

		{"hosts", locales.SetHosts(), "host hosts remote server ssh tailscale tailnet machine linux devbox hosts"},
		{"hosts", locales.SetHostAdd(), "add host address ssh"},

		{"advanced", locales.SetConfigFile(), "configuration ghostty edit file dotfiles"},
		{"advanced", locales.SetDaemon(), "kerod daemon background service restart sessions"},
		{"advanced", locales.SetLog(), "kerod log debug"},
		{"advanced", locales.SetFolder(), "data directory finder"},
		{"advanced", locales.SetReset(), "defaults reset"},
		{"notifications", locales.SetTrayCounts(), "tray-counts menu bar status item count"},
	}
	if runtime.GOOS == "darwin" {
		entries = append(entries, searchEntry{"general", locales.SetAppIcon(), "macos-show-app-icon dock menu bar menubar tray status item hide"},
			searchEntry{"notifications", locales.SetDockBadge(), "dock-badge count"},
			searchEntry{"notifications", locales.SetDockBounce(), "dock-bounce attention"})
	}
	return entries
}

func searchEntries(keysOf func(string) string) []searchEntry {
	out := settingsIndex()
	for _, act := range menuActions {
		keys := keysOf(act.id)
		out = append(out, searchEntry{"keyboard", strings.TrimSuffix(actionTitle(act.id), "…"),
			act.id + " " + guiAction(act.id) + " shortcut keybind " + act.menu + " " + strings.ToLower(keys) + " " + glyphs(keys) + " " + actionWords[act.id]})
	}
	return out
}

var actionWords = map[string]string{
	"settings.open":       "preferences options config configure",
	"cli.install":         "kero command line shell path terminal",
	"app.quitAll":         "exit quit kill stop end all sessions",
	"session.new":         "create add tab terminal shell",
	"session.newHome":     "create add tab terminal shell home directory ~",
	"session.newWorktree": "create add worktree branch checkout agent isolate parallel",
	"conversation.resume": "history agent claude codex pi opencode continue reopen restore past chat",
	"project.open":        "folder directory repo repository workspace add",
	"palette.open":        "switch jump search find command palette",
	"session.attention":   "waiting blocked attention notification needs input agent",
	"agents.toggle":       "agents cockpit inbox approvals thread mail board",
	"agents.new":          "new agent start spawn launch claude codex fan attempts worktree task",
	"machine.keepAwake":   "keep awake sleep suspend caffeinate power inhibit",
	"machine.forwards":    "port forward tunnel localhost link machine remote web server",
	"reply.mention":       "mention at @ name pane agent file folder reply composer",
	"reply.preview":       "preview image picture attachment reply composer full size",
	"agents.artifacts":    "artifacts tml form surface dashboard table screenshot shown agent",
	"popup.close":         "popup float floating overlay dismiss close tml dialog",
	"learn.tour":          "learn tour tutorial help start basics keys guide onboarding",
	"learn.tutor":         "learn tutor tutorial lessons practice keys help",
	"view.celebrate":      "celebrate confetti party sparkle",
	"session.next":        "switch tab forward",
	"session.previous":    "switch tab back backward",
	"session.rename":      "name title label",
	"pane.restart":        "rerun relaunch reload reset shell",
	"pane.close":          "pane remove kill exit",
	"session.close":       "remove kill exit end tab",
	"find.open":           "search look up text grep",
	"find.next":           "search again",
	"find.previous":       "search again back",
	"pane.split.right":    "vertical horizontal side by side new pane",
	"pane.split.down":     "horizontal vertical below new pane",
	"pane.browser":        "browser web page url preview localhost open",
	"browser.address":     "browser web url address go to navigate",
	"pane.zoom":           "maximize fullscreen focus expand",
	"pane.stack.with":     "stack group tabs tile join",
	"pane.stack.next":     "stack group tabs next cycle",
	"pane.stack.previous": "stack group tabs previous cycle",
	"pane.unstack":        "stack group tabs take out split",
	"pane.next":           "switch focus forward",
	"pane.previous":       "switch focus back backward",
	"pane.left":           "focus move navigate",
	"pane.right":          "focus move navigate",
	"pane.up":             "focus move navigate above",
	"pane.down":           "focus move navigate below",
	quickAction:           "quake doom drop down dropdown hotkey global visor guake iterm console",
	"sidebar.toggle":      "show hide sidebar sessions list",
	"changes.toggle":      "git diff branch panel changes review",
	"files.toggle":        "explorer tree folder browse project files",
	"rightSidebar.toggle": "show hide right sidebar panel changes files",
	"text.bigger":         "zoom in font size larger increase text",
	"text.smaller":        "zoom out font size decrease text",
	"text.reset":          "zoom reset font size default text",
}

var pageWords = map[string]string{
	"general":       "preferences startup",
	"appearance":    "theme color dark light font look",
	"terminal":      "font cursor scrollback ghostty",
	"shell":         "env environment variables path command",
	"browser":       "web ad block adblock trackers privacy",
	"notifications": "alerts sound badge dock notify",
	"keyboard":      "shortcuts keybindings keys hotkeys",
	"agents":        "claude codex ai skill cli",
	"hosts":         "remote ssh server machine tailscale",
	"advanced":      "config file daemon kerod log reset",
}

func matches(text string, terms []string) bool {
	text = strings.ToLower(text)
	for _, t := range terms {
		if !strings.Contains(text, t) {
			return false
		}
	}
	return len(terms) > 0
}

func searchResults(query string, keysOf func(string) string) map[string][]string {
	terms := strings.Fields(strings.ToLower(query))
	if len(terms) == 0 {
		return nil
	}
	out := map[string][]string{}
	for _, p := range settingsPages {
		if matches(p.title(), terms) {
			out[p.id] = []string{}
		}
	}
	for _, e := range searchEntries(keysOf) {
		if matches(e.label+" "+e.words, terms) {
			out[e.page] = append(out[e.page], e.label)
		}
	}
	return out
}

var (
	searchHits   map[string]bool
	searchReveal string
)

func searchHighlight(c *ui.Context, el ui.Element, label string, pal *palette, dx, dy float32) {
	hit := searchHits[label]
	t := el.Animate("hit", b2f(hit), dArrive)
	if label == searchReveal {
		el.ScrollIntoView()
	}
	if t > 0 {
		ui.Box(c.Key("hit")).Absolute().Top(-dy).Bottom(-dy).Left(-dx).Right(-dx).Radius(rControl).PassThrough().
			Background(pal.accent.Alpha(0.13*t)).InsetShadow(0, 0, 0, 1, pal.accent.Alpha(0.28*t))
	}
}
