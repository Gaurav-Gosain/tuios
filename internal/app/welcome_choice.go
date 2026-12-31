package app

import (
	"errors"
	"image/color"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

const shortTmuxGlossary = "A window is a tmux pane. A workspace is a tmux window."

const tmuxGlossary = "A window here is a tmux pane. A workspace is a tmux window."

type welcomeChoice struct {
	name, title, text string
}

var (
	welcomeSimple   = welcomeChoice{"simple", "Simple controls", "Click to open, split or close a pane."}
	welcomeKeyboard = welcomeChoice{"keyboard", "Keyboard", "Press i to type. Ctrl+B shows keys."}
	welcomeTmux     = welcomeChoice{"tmux", "tmux keys", ""}
)

func (m *OS) welcomeChoices() []welcomeChoice {
	s := m.presetSuggestion()
	leader := "Ctrl+B"
	if s.leader != "" {
		leader = config.KeyLabel(strings.ToUpper(s.leader))
	}
	tmux := welcomeTmux
	tmux.text = "Press " + leader + ". Window mode is off."
	if s.preset == "tmux" {
		return []welcomeChoice{tmux, welcomeSimple, welcomeKeyboard}
	}
	return []welcomeChoice{welcomeSimple, welcomeKeyboard, tmux}
}

func (m *OS) welcomeUI() *chromekit.Palette {
	base := m.groundUIPtr()
	if base.Depth == chromekit.Depth16 {
		return base
	}
	ui := *base
	ground := m.railGround()
	for _, ink := range []*color.Color{&ui.Accent, &ui.AccentBright, &ui.Fg, &ui.FgDim} {
		*ink = theme.Readable(*ink, ground)
	}
	return &ui
}

type welcomeChoiceHit struct {
	Y, X0, X1 int
	Choice    int
}

// WelcomeQuestionShown reports whether the welcome screen asks the question
// now: the first start, no answer yet, and no pane on screen.
func (m *OS) WelcomeQuestionShown() bool {
	return m.welcomeAsk && !m.hasVisibleWindows()
}

const tmuxHint = "With tmux defaults, press Ctrl+B twice for tuios."

func (m *OS) welcomeInTmux() bool {
	return m.Client == ClientLocal && os.Getenv("TMUX") != "" &&
		m.Settings.LeaderKey == config.DefaultLeaderKey && m.presetSuggestion().leader == ""
}

func (m *OS) welcomeQuestionLines(width, rows int, ui *chromekit.Palette) []string {
	var lines []string
	if rows >= 4 {
		lines = append(lines, boldText(ui.Fg, true, ansi.Truncate("How do you want to use tuios?", width, "…")))
	}
	const settings = "You can change this later in Settings."
	if rows >= 10 && width >= len(settings) {
		lines = append(lines, coloredText(ui.FgDim, settings), "")
	}
	keys := []string{"1", "2", "3"}
	for i, c := range m.welcomeChoices() {
		head := overlay.KeyBadge(keys[i], ui) + " " + boldText(ui.Accent, true, c.title)
		text := c.text
		room := width - lipgloss.Width(head) - 2
		if c.name == welcomeTmux.name && m.welcomeInTmux() {
			switch {
			case width >= len(tmuxHint) && rows >= 8:
				text = "Window mode is off."
			case room >= len("Press Ctrl+B twice."):
				text = "Press Ctrl+B twice."
			default:
				text = "Ctrl+B twice"
			}
		}
		if ansi.StringWidth(text) > room {
			if c.name == welcomeSimple.name {
				text = "Use the mouse."
			} else {
				first, _, _ := strings.Cut(text, ". ")
				text = first + "."
			}
		}
		line := head + "  " + coloredText(ui.FgDim, text)
		if lipgloss.Width(line) > width {
			line = ansi.Truncate(head, width, "…")
		}
		lines = append(lines, line)
	}
	if rows < 5 {
		return lines
	}
	hint := "Press 1, 2 or 3, or click. Esc keeps keyboard controls."
	if width < len(hint) {
		hint = "Press 1, 2 or 3. Esc keeps keyboard controls."
	}
	if width < len(hint) {
		hint = "Press 1, 2 or 3."
	}
	if rows >= 10 {
		lines = append(lines, "")
	}
	lines = append(lines, coloredText(ui.FgDim, ansi.Truncate(hint, width, "…")))
	glossary := tmuxGlossary
	if width < len(glossary) {
		glossary = shortTmuxGlossary
	}
	if rows >= 10 && width >= len(glossary) {
		lines = append(lines, "", coloredText(ui.FgDim, glossary))
	}
	return lines
}

func (m *OS) recordWelcomeChoices(splash string, left, top int) {
	m.welcomeHits = m.welcomeHits[:0]
	choices := m.welcomeChoices()
	for y, line := range strings.Split(splash, "\n") {
		plain := ansi.Strip(line)
		for i, c := range choices {
			at := strings.Index(plain, " "+c.title+"  ")
			if at < 0 && strings.HasSuffix(plain, " "+c.title) {
				at = len(plain) - len(c.title) - 1
			}
			if at < 0 {
				continue
			}
			x0 := left + ansi.StringWidth(plain[:at]) - 3
			m.welcomeHits = append(m.welcomeHits, welcomeChoiceHit{Y: top + y, X0: x0, X1: left + ansi.StringWidth(strings.TrimRight(plain, " ")), Choice: i})
		}
	}
}

// WelcomeChoiceAt is the choice drawn at the cell (x, y), or -1.
func (m *OS) WelcomeChoiceAt(x, y int) int {
	if !m.WelcomeQuestionShown() {
		return -1
	}
	for _, h := range m.welcomeHits {
		if y == h.Y && x >= h.X0 && x < h.X1 {
			return h.Choice
		}
	}
	return -1
}

// WelcomeChoiceKey answers a key while the question is up. It reports whether
// the key was an answer.
func (m *OS) WelcomeChoiceKey(key string) (tea.Cmd, bool) {
	if !m.WelcomeQuestionShown() {
		return nil, false
	}
	switch key {
	case "1", "2", "3":
		return m.ChooseWelcome(int(key[0] - '1')), true
	case "esc":
		m.welcomeAsk = false
		return nil, true
	}
	return nil, false
}

type welcomeSavedMsg struct {
	rollback func()
	title    string
	note     string
	err      error
	wrote    bool
}

// ChooseWelcome takes the answer at index i of the screen's order. Keyboard
// writes nothing. Simple writes profile = "simple". tmux keys writes the
// tmux preset with window mode off, and the leader a tmux.conf names.
func (m *OS) ChooseWelcome(i int) tea.Cmd {
	choices := m.welcomeChoices()
	if i < 0 || i >= len(choices) {
		return nil
	}
	m.welcomeAsk = false
	c := choices[i]
	if c.name == welcomeKeyboard.name || m.UserConfig == nil || m.ConfigReadOnly {
		return nil
	}
	switch c.name {
	case welcomeSimple.name:
		return m.SetProfile(config.ProfileSimple)
	case welcomeTmux.name:
		kb := &m.UserConfig.Keybindings
		off := false
		kb.Preset, kb.LeaderKey, kb.WindowMode = "tmux", m.presetSuggestion().leader, &off
		m.Settings.NoWindowMode = true
	}
	write, err := config.RenderUserConfig(m.UserConfig)
	if err != nil {
		m.ShowNotification("The choice was not saved: "+err.Error(), "error", 0)
		return nil
	}
	write = m.queueSettingsSave(write)
	return func() tea.Msg {
		_, err := write()
		return welcomeSavedMsg{title: c.title, err: err}
	}
}

// SetProfile writes profile = name to the config file and reloads it, so the
// profile applies now. Keyboard is the default, so it takes the line out.
// The Settings row, the palette and the welcome question use it. Before
// Simple goes on, it looks for keys in the config file that win over the
// Simple values, and asks about them.
func (m *OS) SetProfile(name string) tea.Cmd {
	if m.UserConfig == nil || m.ConfigReadOnly {
		m.ShowNotification("This client cannot change the config file.", "warning", m.Settings.NotificationWarningDuration)
		return nil
	}
	if name == config.ProfileSimple {
		return m.turnOnSimple()
	}
	return m.writeProfile(name, nil, "")
}

type profileAttempt struct {
	cfg      *config.UserConfig
	previous string
	err      error
	earlier  *profileAttempt
}

func (m *OS) writeProfile(name string, remove []config.ProfileOverride, note string) tea.Cmd {
	if m.UserConfig == nil || m.ConfigReadOnly {
		return nil
	}
	cfg := m.UserConfig
	previous := cfg.Profile
	title := "Keyboard controls"
	m.UserConfig.Profile = ""
	if name == config.ProfileSimple {
		title = "Simple controls"
		m.UserConfig.Profile = config.ProfileSimple
	}
	prior := m.profileWrite
	write, err := config.RenderProfileChoice(cfg, func() []error {
		var failed []error
		for p := prior; p != nil && p.cfg == cfg; p = p.earlier {
			failed = append(failed, p.err)
		}
		return failed
	})
	if err != nil {
		cfg.Profile = previous
		m.ShowNotification("The choice was not saved: "+err.Error(), "error", 0)
		return nil
	}
	attempt := &profileAttempt{}
	m.profileWrite = attempt
	saved := false
	submit := write
	write = m.queueSettingsSave(func() (config.WriteNote, error) {
		wn, err := submit()
		saved = err == nil
		if err != nil {
			attempt.cfg, attempt.previous, attempt.err = cfg, previous, err
			if prior != nil && prior.cfg == cfg {
				attempt.earlier = prior
			}
		}
		return wn, err
	})
	var drop func() (config.WriteNote, error)
	if len(remove) > 0 {
		drop = m.queueSettingsSave(func() (config.WriteNote, error) {
			if !saved {
				return config.WriteNote{}, nil
			}
			path, err := config.GetConfigPath()
			if err != nil {
				return config.WriteNote{}, err
			}
			return config.RemoveConfigKeys(path, remove)
		})
	}
	return func() tea.Msg {
		if _, err := write(); err != nil {
			return welcomeSavedMsg{title: title, err: err, rollback: func() {
				if m.UserConfig == cfg && m.profileWrite == attempt {
					m.profileWrite = nil
					for failed := attempt; failed != nil; failed = failed.earlier {
						cfg.Profile = failed.previous
						config.RewindSave(cfg, failed.err)
					}
				}
			}}
		}
		if drop == nil {
			return welcomeSavedMsg{title: title, note: note}
		}
		wn, err := drop()
		if err != nil {
			return welcomeSavedMsg{title: title, err: err, wrote: true}
		}
		if len(wn.Kept) > 0 {
			return welcomeSavedMsg{title: title, err: errors.New(wn.Message()), wrote: true}
		}
		if msg := wn.Message(); msg != "" {
			note += " " + msg
		}
		return welcomeSavedMsg{title: title, note: note}
	}
}

func (m *OS) profileItem() settingItem {
	item := boolItem("Simple controls", "Buttons on the dock, no window mode, and a workspace is a tab.",
		func() bool { return m.UserConfig.Simple() },
		func(m *OS, v bool) {})
	item.adjust = nil
	item.Covers = []string{"profile"}
	item.activate = func(m *OS) tea.Cmd {
		if m.UserConfig.Simple() {
			return m.SetProfile(config.ProfileKeyboard)
		}
		return m.SetProfile(config.ProfileSimple)
	}
	return item
}

func (m *OS) handleWelcomeSaved(msg welcomeSavedMsg) tea.Cmd {
	if msg.wrote {
		m.ShowNotification("tuios could not remove your settings. "+msg.err.Error(), "warning", 0)
		return m.ReloadConfigFromDisk()
	}
	if msg.err != nil {
		if msg.rollback != nil {
			msg.rollback()
		} else {
			config.RewindSave(m.UserConfig, msg.err)
		}
		m.ShowNotification("The choice was not saved: "+msg.err.Error(), "error", 0)
		return nil
	}
	note := msg.note
	if note == "" {
		note = msg.title + " are on."
	}
	m.ShowNotification(note+" Change them in Settings, under Behavior.", "success", m.Settings.NotificationWarningDuration)
	return m.ReloadConfigFromDisk()
}
