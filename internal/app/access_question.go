package app

import (
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

const (
	accessReadFirst = 700 * time.Millisecond
	accessAskFor    = 2 * time.Minute
)

// AccessQuestion is the access dialog on a screen of its own, for the question
// that another machine shows over ssh.
type AccessQuestion struct {
	// Answer is Yes or No, or empty when the person gave no answer.
	Answer string
	m      *OS
	ready  bool
}

type accessWait bool

// NewAccessQuestion shows the request it, asked on the machine here. It asks the
// terminal for nothing first: the person can press a key at once.
func NewAccessQuestion(userConfig *config.UserConfig, settings *config.Settings, it session.AttentionItem, here string) *AccessQuestion {
	m := NewOS(OSOptions{Client: ClientLocal, UserConfig: userConfig, Settings: settings, Caps: &HostCapabilities{}})
	m.Settings.SidebarEnabled = false
	it.ID = overlayKindAccess
	m.showAccessItem(it, false)
	m.access.from = printableTitle(here)
	return &AccessQuestion{m: m}
}

// Init starts the time before a key counts, and the time that the question
// stays.
func (q *AccessQuestion) Init() tea.Cmd {
	return tea.Batch(
		tea.Tick(accessReadFirst, func(time.Time) tea.Msg { return accessWait(true) }),
		tea.Tick(accessAskFor, func(time.Time) tea.Msg { return accessWait(false) }),
	)
}

// Update takes y, n and esc, and the keys that show the next lines.
func (q *AccessQuestion) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	pager := &q.m.access.pager
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		q.m.Width, q.m.Height = msg.Width, msg.Height
	case tea.ColorProfileMsg:
		theme.SetColorProfile(msg.Profile)
	case accessWait:
		if q.ready = true; !msg {
			return q, q.m.QuitCmd()
		}
	case tea.KeyPressMsg:
		switch key := msg.String(); {
		case key == "esc", key == "ctrl+c":
			return q, q.m.QuitCmd()
		case key == "down", key == "pgdown":
			pager.next()
		case key == "up", key == "pgup":
			pager.back()
		case q.ready && key == "n", q.ready && key == "y" && !pager.unread():
			q.Answer = map[string]string{"y": "Yes", "n": "No"}[key]
			return q, q.m.QuitCmd()
		}
	}
	return q, nil
}

// View draws the dialog in the middle of the screen.
func (q *AccessQuestion) View() tea.View {
	box, _, _ := q.m.renderAccess()
	v := tea.NewView(lipgloss.Place(q.m.Width, q.m.Height, lipgloss.Center, lipgloss.Center, box))
	v.AltScreen = true
	return v
}
