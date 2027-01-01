package app

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	kcell "tuios.dev/cell"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func (m *OS) tourLine(t *testing.T, title string) string {
	t.Helper()
	m.tourTo(t, title)
	return strings.ReplaceAll(m.tour.view.Steps[m.tour.at].Text, "`", "")
}

func tourPress(m *OS, k tea.KeyPressMsg) bool {
	_, taken := m.TourInput(k)
	return taken
}

// TestTourWaitsForTheWelcomeQuestion holds the tour back while the first start
// asks how the person wants to work. The card lay on the question, and the tour
// took the keys that answer it.
func TestTourWaitsForTheWelcomeQuestion(t *testing.T) {
	m := tourOS(t)
	m.Windows, m.FocusedWindow = nil, -1
	m.welcomeAsk = true
	m.StartTour("start")
	m.syncTour()
	if m.tourShows() || tourPress(m, tea.KeyPressMsg{Code: '1', Text: "1"}) {
		t.Fatal("the tour is over the question, or it took the answer")
	}
	m.welcomeAsk = false
	m.syncTour()
	if !m.tourShows() || !tourPress(m, tea.KeyPressMsg{Code: tea.KeyEnter}) {
		t.Fatal("the tour did not come back after the answer")
	}
}

// TestTourNamesTheKeysOfThePerson holds each step to a key that works for this
// person: a key they moved, none for a key they took away, and the leader two
// times in tmux, which keeps the first one for itself.
func TestTourNamesTheKeysOfThePerson(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, c := range []struct {
		name, title, want string
		set               func(m *OS, kb *config.KeybindingsConfig)
	}{
		{"default", "Split it", "Press Ctrl+b then | to open", nil},
		{"moved", "Split it", "Press Ctrl+b then ; to open", func(_ *OS, kb *config.KeybindingsConfig) {
			kb.PrefixMode["split_vertical"] = []string{";"}
		}},
		{"tmux", "Split it", "Press Ctrl+b then Ctrl+b then | to open", func(m *OS, _ *config.KeybindingsConfig) {
			m.Client = ClientLocal
			t.Setenv("TMUX", "/tmp/tmux,1,0")
		}},
		{"tmux menu", "The menu", "Press Ctrl+b then Ctrl+b and wait", func(m *OS, _ *config.KeybindingsConfig) {
			m.Client = ClientLocal
			t.Setenv("TMUX", "/tmp/tmux,1,0")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("TMUX", "")
			m := tourOS(t)
			cfg := config.DefaultConfig()
			if c.set != nil {
				c.set(m, &cfg.Keybindings)
			}
			m.KeybindRegistry = config.NewKeybindRegistry(cfg)
			m.Mode = TerminalMode
			m.StartTour("start")
			if got := m.tourLine(t, c.title); !strings.Contains(got, c.want) {
				t.Errorf("the step says %q, want %q", got, c.want)
			}
		})
	}
}

// TestTourWithoutAKey says so when the person has no key for a step, and the
// step still waits for the real thing.
func TestTourWithoutAKey(t *testing.T) {
	m := tourOS(t)
	cfg := config.DefaultConfig()
	for _, table := range []map[string][]string{cfg.Keybindings.PrefixMode, cfg.Keybindings.WindowManagement, cfg.Keybindings.Layout} {
		if _, ok := table["split_vertical"]; ok {
			table["split_vertical"] = []string{}
		}
	}
	m.KeybindRegistry = config.NewKeybindRegistry(cfg)
	m.StartTour("start")
	got := m.tourLine(t, "Split it")
	if !strings.HasPrefix(got, "You have no key for this. Press Ctrl+p") || !m.tour.view.Waits() {
		t.Errorf("the step says %q, waits %v", got, m.tour.view.Waits())
	}
}

// TestTourOfferWaitsForItsTurn makes the offer after the other messages, in a
// length that fits, and starts the tour from it. The offer went up under the
// message about the welcome choice, and nobody saw it.
func TestTourOfferWaitsForItsTurn(t *testing.T) {
	for _, c := range []struct {
		width  int
		simple bool
		want   string
	}{
		{120, false, "New to tuios? Press Ctrl+p and type tour."},
		{80, false, "New? Press Ctrl+p, type tour."},
		{80, true, "New? Click for a tour."},
	} {
		m := tourOS(t)
		m.Width, m.Settings.Simple = c.width, c.simple
		m.Settings.NotificationDuration = time.Second
		m.ShowNotification("Simple controls are on.", "success", time.Minute)
		m.tourOffer = "start"
		m.offerTour()
		if len(m.Notifications) != 1 || m.tourOffer == "" {
			t.Fatal("the offer did not wait for the message before it")
		}
		m.Notifications = nil
		m.offerTour()
		if len(m.Notifications) != 1 || m.Notifications[0].Message != c.want {
			t.Fatalf("at %d columns the offer is %+v, want %q", c.width, m.Notifications, c.want)
		}
		if !m.JumpToNotification() || !m.tour.on || len(m.Notifications) != 0 {
			t.Error("the offer did not start the tour, or it stays while the tour runs")
		}
	}
}

// TestTourLeavesTheShortcutsAlone lets the leader and the global keys through
// on a step to read, since the card names them. On the last step they end the
// tour. A letter still goes nowhere.
func TestTourLeavesTheShortcutsAlone(t *testing.T) {
	m := tourOS(t)
	m.StartTour("start")
	m.tourTo(t, "The dock")
	if !tourPress(m, tea.KeyPressMsg{Code: 'x', Text: "x"}) {
		t.Error("a letter went to the pane under a step to read")
	}
	if tourPress(m, tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl}) || !m.tour.on {
		t.Error("the tour kept the leader, or ended for it")
	}
	m.tourTo(t, "Find the rest")
	if tourPress(m, tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl}) {
		t.Error("the last step names the key of the palette and keeps it")
	}
	if m.TourOpen() && m.tour.view.IsOpen() {
		t.Error("the last step stays open over the palette")
	}
}

// TestTourTellsTheScreenReader gives the card to a screen reader as the part
// with the focus.
func TestTourTellsTheScreenReader(t *testing.T) {
	m := tourOS(t)
	m.Settings.ScreenReader = true
	m.StartTour("start")
	m.tourTo(t, "Split it")
	m.drawTour(newFrameCanvas(kcell.NewTable(), nil, 120, 34), time.Now().Add(time.Hour))
	tr := m.a11yTree()
	if !strings.HasPrefix(tr.Focus, "tour:") {
		t.Fatalf("the focus is on %q", tr.Focus)
	}
	cur, ok := m.viewCursor()
	if x, y := m.tour.view.Caret(); !ok || cur == nil || cur.X != x || cur.Y != y {
		t.Errorf("the cursor is at %+v, want the title at %d, %d", cur, x, y)
	}
}

// TestTourKeepsOffTheMenu makes the card a strip at 80 by 24, where the menu
// fills the screen. The card lay in the middle of the menu.
func TestTourKeepsOffTheMenu(t *testing.T) {
	m := tourOS(t)
	m.Width, m.Height = 80, 24
	m.StartTour("start")
	m.tourTo(t, "The menu")
	m.PrefixActive, m.LastPrefixTime = true, time.Now().Add(-time.Minute)
	m.syncTour()
	m.drawTour(newFrameCanvas(kcell.NewTable(), nil, 80, 24), time.Now().Add(time.Hour))
	if c := m.tour.view.Rect(); c.W != 80 {
		t.Errorf("the card is at %+v, want a strip along the edge", c)
	}
}

func TestTourLeavesAgentReplyInputAlone(t *testing.T) {
	m, _ := replyOS(t)
	m.Width, m.Height = 120, 34
	m.SidebarAgentsSeen = true
	m.StartTour("agents")
	m.tourTo(t, "Answer it")
	if !m.openInboxReply("here", "w-2", "worker", "", false) || !m.tourShows() {
		t.Fatal("Expected the reply editor and tour")
	}
	if _, taken := m.TourInput(tea.PasteMsg{Content: "build"}); taken {
		t.Error("The tour took the reply paste")
	}
	if tourPress(m, tea.KeyPressMsg{Code: tea.KeyEnter}) {
		t.Error("The tour took Enter from the reply editor")
	}
}
