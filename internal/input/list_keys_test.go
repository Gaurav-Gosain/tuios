package input

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func navKey(name string) tea.KeyPressMsg {
	switch name {
	case "home":
		return tea.KeyPressMsg{Code: tea.KeyHome}
	case "end":
		return tea.KeyPressMsg{Code: tea.KeyEnd}
	case "pgup":
		return tea.KeyPressMsg{Code: tea.KeyPgUp}
	case "pgdown":
		return tea.KeyPressMsg{Code: tea.KeyPgDown}
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "G":
		return tea.KeyPressMsg{Code: 'g', ShiftedCode: 'G', Mod: tea.ModShift, Text: "G"}
	}
	return press(name)
}

func listKeysOS(t *testing.T) *app.OS {
	t.Helper()
	cfg := config.DefaultConfig()
	o := app.NewOS(app.OSOptions{UserConfig: cfg, KeybindRegistry: config.NewKeybindRegistry(cfg)})
	o.Settings.WrapLists = true
	o.Width, o.Height = 120, 40
	return o
}

// TestEveryListTakesTheSameMovementKeys drives each list overlay through its
// real input handler: home and end reach the ends, the page keys move a page
// and stop at the end rather than wrapping, and up on the first row wraps.
func TestEveryListTakesTheSameMovementKeys(t *testing.T) {
	type list struct {
		name    string
		open    func(o *app.OS)
		handle  func(tea.KeyPressMsg, *app.OS) (*app.OS, tea.Cmd)
		cursor  func(o *app.OS) int
		n       func(o *app.OS) int
		letters bool
	}
	lists := []list{
		{
			name:    "settings",
			open:    func(o *app.OS) { o.OpenSettings() },
			handle:  handleSettingsInput,
			cursor:  func(o *app.OS) int { return o.SettingsCursor() },
			n:       func(o *app.OS) int { return o.SettingsRowCount() },
			letters: true,
		},
		{
			name: "command palette",
			open: func(o *app.OS) {
				o.ShowCommandPalette = true
				o.PaletteItems = []app.CommandPaletteItem{{Name: "one"}, {Name: "two"}, {Name: "three"}, {Name: "four"}}
			},
			handle: func(msg tea.KeyPressMsg, o *app.OS) (*app.OS, tea.Cmd) {
				out, cmd, _ := overlayKey("palette", msg, o)
				return out, cmd
			},
			cursor: func(o *app.OS) int { return paletteCursor(o) },
			n:      func(*app.OS) int { return 4 },
		},
		{
			name: "quit menu",
			open: func(o *app.OS) {
				o.QuitMenuItems = []app.QuitMenuItem{{Label: "a"}, {Label: "b"}, {Label: "c"}}
			},
			handle:  handleQuitMenuKey,
			cursor:  func(o *app.OS) int { return o.QuitMenuCursor() },
			n:       func(*app.OS) int { return 3 },
			letters: true,
		},
		{
			name:    "dock editor",
			open:    func(o *app.OS) { o.OpenDockEditor() },
			handle:  handleDockEditorInput,
			cursor:  func(o *app.OS) int { return o.DockEditorCursor() },
			n:       nil,
			letters: true,
		},
	}
	for _, l := range lists {
		t.Run(l.name, func(t *testing.T) {
			o := listKeysOS(t)
			l.open(o)

			o, _ = l.handle(navKey("end"), o)
			last := l.cursor(o)
			if l.n != nil && last != l.n(o)-1 {
				t.Errorf("end went to %d, want the last row %d", last, l.n(o)-1)
			}
			o, _ = l.handle(navKey("home"), o)
			first := l.cursor(o)
			if first >= last {
				t.Fatalf("home went to %d, which is not above end's %d", first, last)
			}
			o, _ = l.handle(navKey("pgup"), o)
			if got := l.cursor(o); got != first {
				t.Errorf("page up from the first row went to %d; a page must not wrap", got)
			}
			o, _ = l.handle(navKey("up"), o)
			if got := l.cursor(o); got != last {
				t.Errorf("up on the first row went to %d, want the last %d", got, last)
			}
			o, _ = l.handle(navKey("pgdown"), o)
			if got := l.cursor(o); got != last {
				t.Errorf("page down from the last row went to %d; a page must not wrap", got)
			}
			if l.letters {
				o, _ = l.handle(press("g"), o)
				if got := l.cursor(o); got != first {
					t.Errorf("g went to %d, want the first row %d", got, first)
				}
				o, _ = l.handle(navKey("G"), o)
				if got := l.cursor(o); got != last {
					t.Errorf("G went to %d, want the last row %d", got, last)
				}
			}
		})
	}
}

// TestAFilteredListKeepsItsLetters: g in a list with a filter is a letter of
// the query, not a jump.
func TestAFilteredListKeepsItsLetters(t *testing.T) {
	o := listKeysOS(t)
	o.ShowCommandPalette = true
	o.PaletteItems = []app.CommandPaletteItem{{Name: "one"}, {Name: "gone"}}
	o, _, _ = overlayKey("palette", press("g"), o)
	if paletteQuery(o) != "g" {
		t.Errorf("g in the palette left the query %q, want it typed", paletteQuery(o))
	}
}

func paletteQuery(o *app.OS) string {
	q, _ := o.ListPickerShows()
	return q
}

func paletteCursor(o *app.OS) int {
	_, c := o.ListPickerShows()
	return c
}

func TestPickerOverlayKeyTranslation(t *testing.T) {
	msg := tea.KeyPressMsg{Code: 'т', BaseCode: 'n', Text: "т", Mod: tea.ModCtrl}
	for _, kind := range []string{"palette", "effectpicker"} {
		t.Run(kind, func(t *testing.T) {
			o := listKeysOS(t)
			want := 0
			if kind == "palette" {
				o.OpenCommandPalette()
			} else {
				o.ShowEffectPicker = true
				want = 1
			}
			out, _, handled := overlayKey(kind, msg, o)
			if !handled || out != o {
				t.Fatal("The overlay did not handle the key.")
			}
			if _, got := o.ListPickerShows(); got != want {
				t.Errorf("cursor at %d, want %d", got, want)
			}
		})
	}
}

func TestLayoutOverlayClosesBothModes(t *testing.T) {
	for _, save := range []bool{true, false} {
		o := listKeysOS(t)
		if save {
			o.OpenLayoutSave()
		} else {
			o.ShowLayoutPicker = true
		}
		out, cmd, handled := overlayKey("layout", tea.KeyPressMsg{Code: tea.KeyEsc}, o)
		if out != o || cmd != nil || !handled || o.ShowLayoutPicker {
			t.Errorf("Escape did not close the layout picker in save mode %t", save)
		}
	}
}
