package input

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

type osState struct {
	windows      int
	focused      int
	mode         app.Mode
	autoTiling   bool
	showHelp     bool
	showSettings bool
	showPalette  bool
	showLayout   bool
	showGoto     bool
	workspace    int
	renaming     bool
	prefixActive bool
}

func snapshotOS(o *app.OS) osState {
	return osState{
		windows:      len(o.Windows),
		focused:      o.FocusedWindow,
		mode:         o.Mode,
		autoTiling:   o.AutoTiling,
		showHelp:     o.ShowHelp,
		showSettings: o.ShowSettings,
		showPalette:  o.ShowCommandPalette,
		showLayout:   o.ShowLayoutPicker,
		showGoto:     o.GotoPickerOpen(),
		workspace:    o.CurrentWorkspace,
		renaming:     o.Renaming(),
		prefixActive: o.PrefixActive,
	}
}

func helpModalOS(t *testing.T) *app.OS {
	t.Helper()

	m := &app.OS{
		Settings:         config.Global,
		NumWorkspaces:    9,
		CurrentWorkspace: 1,
		WorkspaceFocus:   make(map[int]int),
		Width:            120,
		Height:           40,
		FocusedWindow:    0,
		Mode:             app.WindowManagementMode,
		ShowHelp:         true,
		HelpCategory:     -1,
		KeybindRegistry:  config.NewKeybindRegistry(config.DefaultConfig()),
	}

	for i := range 2 {
		id := "help-modal-window-" + string(rune('a'+i))
		ptyData := make(chan struct{}, 1)
		done := make(chan struct{})
		go func() {
			for {
				select {
				case <-ptyData:
				case <-done:
					return
				}
			}
		}()
		t.Cleanup(func() { close(done) })

		win := terminal.NewDaemonWindow(id, "help", 0, 0, 40, 12, i, "pty-"+id, ptyData, config.DefaultScrollbackLines)
		if win == nil {
			t.Fatal("NewDaemonWindow returned nil")
		}
		win.Workspace = 1
		t.Cleanup(win.Close)
		m.Windows = append(m.Windows, win)
	}

	return m
}

// TestHelpOverlaySwallowsUnhandledKeys pins the help overlay being modal in
// window-management mode.
//
// The overlay handled esc/q/?/arrows/'/' and search typing and then fell
// through to the ordinary window-manager dispatch for everything else, from
// behind a panel covering most of the screen. n created and focused a window,
// x closed one, t toggled tiling, ',' stacked the settings page on top of help:
// state changed with nothing on screen to say so, and the same keystroke did
// two different things depending on which mode help had been opened from, since
// terminal mode already ignored what it did not handle.
//
// The table is deliberately wider than the three keys demonstrated on screen: a
// missing catch-all leaks every binding, so the guard should be against the
// whole bound set rather than against the examples. t is not in it, because the
// help starts the tour with it. TestHelpKeyTStartsTheTour has that key.
func TestHelpOverlaySwallowsUnhandledKeys(t *testing.T) {
	keys := []string{
		"n", "x", "f", "m", "z", "w", "s", "c", "d", "i", ",",
		"h", "j", "k", "l", "-", "|", ".", "<", ">", "=", "[", "]",
		"1", "2", "3", "4", "5", "6", "7", "8", "9",
	}

	for _, key := range keys {
		t.Run(key, func(t *testing.T) {
			m := helpModalOS(t)
			before := snapshotOS(m)

			msg := tea.KeyPressMsg{Code: rune(key[0]), Text: key}
			out, _ := HandleWindowManagementModeKey(msg, m)

			if got := snapshotOS(out); got != before {
				t.Errorf("%q changed the model with the help overlay open:\n got %+v\nwant %+v", key, got, before)
			}
		})
	}
}

// TestHelpKeyTStartsTheTour checks that t in the help closes the help and
// starts the tour, and does not also toggle tiling as it does behind the help.
func TestHelpKeyTStartsTheTour(t *testing.T) {
	m := helpModalOS(t)
	tiling, windows := m.AutoTiling, len(m.Windows)
	out, _ := HandleWindowManagementModeKey(tea.KeyPressMsg{Code: 't', Text: "t"}, m)
	if out.ShowHelp || !out.TourOpen() {
		t.Errorf("help open: %t, tour open: %t", out.ShowHelp, out.TourOpen())
	}
	if out.AutoTiling != tiling || len(out.Windows) != windows {
		t.Errorf("t also changed the windows: tiling %t, %d windows", out.AutoTiling, len(out.Windows))
	}
}
