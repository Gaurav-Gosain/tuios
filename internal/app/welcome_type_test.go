package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/charmbracelet/x/ansi"
)

func TestWelcomeShowsHowToTypeUntilFirstEntry(t *testing.T) {
	m := newNarrowOS(t, 80, 24)
	m.paneEntered = false
	m.UserConfig.Keybindings.ModeControl["enter_terminal_mode"] = []string{"f6"}
	m.KeybindRegistry = config.NewKeybindRegistry(m.UserConfig)
	render := func() string {
		m.renderOverlays()
		return ansi.Strip(m.welcome.box)
	}
	if got := render(); !strings.Contains(got, "F6 to type") {
		t.Fatalf("missing the typing key before the first pane:\n%s", got)
	}
	if got := ansi.Strip(m.welcomeBox(34, 10)); !strings.Contains(got, "then F6 to type") {
		t.Errorf("the compact hint splits the typing instruction:\n%s", got)
	}
	m.paneEntered = true
	if got := render(); strings.Contains(got, "to type") {
		t.Errorf("the hint survived first entry:\n%s", got)
	}
	m.paneEntered = false
	m.Settings.NoWindowMode = true
	if got := render(); strings.Contains(got, "to type") {
		t.Errorf("window mode is off:\n%s", got)
	}
}

func TestPaneTypingHintAfterNotice(t *testing.T) {
	m := newNarrowOS(t, 80, 24)
	m.Windows = keystrokeOS(t, 1, 80, 24).Windows
	m.FocusedWindow = 0
	m.Mode = WindowManagementMode
	m.paneEntered = false
	m.UserConfig.Keybindings.ModeControl["enter_terminal_mode"] = []string{"f6"}
	m.KeybindRegistry = config.NewKeybindRegistry(m.UserConfig)
	m.noteWindowCreated(1)
	label := func() string { return m.CalculateDockLayout().ModeLabel }
	if got := label(); strings.Contains(got, "to type") {
		t.Errorf("the dock repeats the notice: %s", got)
	}
	m.Notifications = nil
	if got := label(); !strings.Contains(got, "F6 to type") {
		t.Errorf("no key at the prompt after the notice expired: %s", got)
	}
	m.ChooseMode(TerminalMode, ModeCauseClick)
	m.ChooseMode(WindowManagementMode, ModeCauseAction)
	if got := label(); strings.Contains(got, "to type") {
		t.Errorf("the hint survived first entry: %s", got)
	}
}

func TestWelcomeSimpleWithWindowMode(t *testing.T) {
	m := newNarrowOS(t, 80, 24)
	m.paneEntered = false
	m.Settings.Simple = true
	m.Settings.NoWindowMode = true
	m.renderOverlays()
	if got := ansi.Strip(m.welcome.box); strings.Contains(got, "to type") {
		t.Errorf("Simple controls accept input immediately:\n%s", got)
	}
	m.Settings.NoWindowMode = false
	m.renderOverlays()
	if got := ansi.Strip(m.welcome.box); !strings.Contains(got, "new terminal, then i to type") {
		t.Errorf("keeping window mode needs the typing key:\n%s", got)
	}
	m.Windows = keystrokeOS(t, 1, 80, 24).Windows
	m.FocusedWindow = 0
	m.Mode = WindowManagementMode
	if hint := m.typingHint(); !strings.Contains(hint, "i to type") {
		t.Errorf("missing the key at the first prompt: %q", hint)
	}
}

func TestPaneTypingHintWithSimpleDock(t *testing.T) {
	m := newNarrowOS(t, 100, 28)
	m.Windows = keystrokeOS(t, 1, 100, 28).Windows
	m.FocusedWindow = 0
	m.Mode = WindowManagementMode
	m.paneEntered = false
	m.Settings.Simple = true
	m.Settings.NoWindowMode = false
	cfg, err := config.ParseUserConfig([]byte("profile = \"simple\"\n[keybindings]\nwindow_mode = true\n"))
	if err != nil {
		t.Fatal(err)
	}
	m.dockPlan = buildDockPlan(cfg)
	dock := func() string {
		row, _ := m.renderDockString()
		return ansi.Strip(row)
	}
	idle := dock()
	m.noteWindowCreated(1)
	m.Notifications = nil
	withHint := dock()
	if !strings.Contains(withHint, "i to type") {
		t.Errorf("the Simple dock lost the typing key when the notice ended: %q", withHint)
	}
	if strings.Replace(withHint, "i to type", strings.Repeat(" ", len("i to type")), 1) != idle {
		t.Errorf("the reminder moved the controls:\n%s\n%s", idle, withHint)
	}
	m.ChooseMode(TerminalMode, ModeCauseClick)
	m.ChooseMode(WindowManagementMode, ModeCauseAction)
	if got := dock(); strings.Contains(got, "to type") {
		t.Errorf("the reminder survived first entry: %q", got)
	}
}

func TestWelcomeSimpleHintClicks(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {120, 30}} {
		m := newNarrowOS(t, size[0], size[1])
		m.Settings.Simple = true
		m.Settings.NoWindowMode = true
		m.renderOverlays()
		reserve := m.viewReserve()
		for label, action := range map[string]string{"new terminal": "new_window", "help": "toggle_help", "settings": "open_settings"} {
			found := false
			for row, line := range strings.Split(ansi.Strip(m.welcome.box), "\n") {
				before, _, ok := strings.Cut(line, label)
				if !ok {
					continue
				}
				found = true
				x, y := reserve.Left+ansi.StringWidth(before), reserve.Top+row
				for _, col := range []int{x - 3, x, x + len(label) - 1} {
					if got := m.WelcomeActionAt(col, y); got != action {
						t.Errorf("%v %s at %d,%d gives %q", size, label, col, y, got)
					}
				}
				if m.WelcomeActionAt(x+len(label), y) != "" {
					t.Errorf("click after %s runs an action", label)
				}
				m.welcomeAsk = true
				if m.WelcomeActionAt(x, y) != "" {
					t.Error("a previous hint covers the welcome question")
				}
				m.welcomeAsk = false
			}
			if !found {
				t.Errorf("missing %s at %v", label, size)
			}
		}
	}
}
