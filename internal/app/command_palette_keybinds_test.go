package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func paletteOS(t *testing.T) *OS {
	t.Helper()
	cfg := config.DefaultConfig()
	return &OS{Settings: config.Global, UserConfig: cfg, KeybindRegistry: config.NewKeybindRegistry(cfg)}
}

// TestUnbindIsFindableByItsOwnWord. Someone who wants a key back searches for
// "unbind", not for "keybind manager".
//
// Negative control: delete the "Unbind a key" row and this fails.
func TestUnbindIsFindableByItsOwnWord(t *testing.T) {
	for _, word := range []string{"unbind", "rebind"} {
		hits := FilterCommandPalette(GetCommandPaletteItems(), word)
		if len(hits) == 0 {
			t.Errorf("nothing in the palette answers to %q", word)
			continue
		}
		if hits[0].Action == nil && hits[0].Bind == "" {
			t.Errorf("the first hit for %q does nothing", word)
		}
	}
}

// TestActionRowsStayOutOfAnOrdinarySearch is why the rows sit behind a token.
// There are a few hundred of them and around twenty commands, and letting them
// into the default list would mean the palette no longer answers the question
// it was opened for.
//
// Negative control: drop the item.Keybind == keybinds partition from
// FilterCommandPalette and this fails: "window" alone returns dozens of action
// rows alongside the commands.
func TestActionRowsStayOutOfAnOrdinarySearch(t *testing.T) {
	m := paletteOS(t)
	m.PaletteKeybindItems = getKeybindPaletteItems(m)
	if len(m.PaletteKeybindItems) == 0 {
		t.Fatal("no action rows were built")
	}
	m.rebuildPaletteItems()

	for _, query := range []string{"", "window", "close", "keybind"} {
		for _, item := range FilterCommandPalette(m.allPaletteItems(), query) {
			if item.Keybind {
				t.Errorf("query %q returned the action row %q without the token", query, item.Name)
				break
			}
		}
	}
}

// TestTokenFindsAnActionByEitherName. A user who read config.toml searches for
// "close_window"; a user who read the overlay searches for "close". Both
// have to work, or the row is only findable by people who already know where it
// came from.
//
// Negative control: build the row's Name from the description alone and the
// action-name half fails.
func TestTokenFindsAnActionByEitherName(t *testing.T) {
	m := paletteOS(t)
	m.PaletteKeybindItems = getKeybindPaletteItems(m)
	m.rebuildPaletteItems()

	for _, query := range []string{"#close_window", "#close window"} {
		hits := FilterCommandPalette(m.allPaletteItems(), query)
		if len(hits) == 0 {
			t.Errorf("%q found nothing", query)
			continue
		}
		found := false
		for _, h := range hits {
			if !h.Keybind {
				t.Errorf("%q returned the non-action row %q", query, h.Name)
			}
			if strings.Contains(h.Name, "close_window") {
				found = true
			}
		}
		if !found {
			t.Errorf("%q did not find a close_window row; got %v", query, paletteNames(hits))
		}
	}
}

// TestABareTokenListsEveryAction, which is the answer to "what can I rebind".
//
// Negative control: make splitPaletteKeybinds require text after the token and
// this fails.
func TestABareTokenListsEveryAction(t *testing.T) {
	m := paletteOS(t)
	m.PaletteKeybindItems = getKeybindPaletteItems(m)
	m.rebuildPaletteItems()

	hits := FilterCommandPalette(m.allPaletteItems(), "#")
	if len(hits) != len(m.PaletteKeybindItems) {
		t.Errorf("a bare token returned %d rows, want all %d actions", len(hits), len(m.PaletteKeybindItems))
	}
}

// TestPaletteListsEveryAction holds the palette to the action table: every
// action a person can read about has a "#" row, bound or not. The row shows
// the key, or says that the action is unbound, and an old name of the action
// finds it.
//
// Negative control: take the config.VisibleActions loop out of
// getKeybindPaletteItems. The actions that no key table names, such as
// toggle_mouse and stop_recording, lose their rows and this fails.
func TestPaletteListsEveryAction(t *testing.T) {
	m := paletteOS(t)
	rows := map[string]CommandPaletteItem{}
	for _, it := range getKeybindPaletteItems(m) {
		rows[it.Bind] = it
	}
	for _, spec := range config.VisibleActions() {
		it, ok := rows[spec.Name]
		if !ok {
			t.Errorf("the action %s has no palette row", spec.Name)
			continue
		}
		if it.Shortcut == "" {
			t.Errorf("the row of %s names no key and does not say it is unbound", spec.Name)
		}
		for _, alias := range spec.Aliases {
			if hits := FilterCommandPalette([]CommandPaletteItem{it}, "#"+alias); len(hits) == 0 {
				t.Errorf("the old name %s does not find the row of %s", alias, spec.Name)
			}
		}
	}
}

func TestPaletteBuildsActionRowsOnDemand(t *testing.T) {
	m := paletteOS(t)
	m.OpenCommandPalette()
	m.filteredPaletteItems()
	if m.PaletteKeybindItems != nil {
		t.Fatal("the empty palette built action rows")
	}
	for _, query := range []string{" #", "theme", "#", "theme"} {
		m.paletteList.Query.Set(query)
		rows := m.filteredPaletteItems()
		keys, _ := splitPaletteKeybinds(query)
		if keys {
			if len(rows) == 0 || len(rows) != len(m.PaletteKeybindItems) {
				t.Fatalf("%q returned %d rows for %d actions", query, len(rows), len(m.PaletteKeybindItems))
			}
			continue
		}
		found := false
		for _, row := range rows {
			if row.Keybind {
				t.Fatal("a keybinding appeared in a text search")
			}
			found = found || row.Setting
		}
		if !found {
			t.Fatal("the search did not find a theme setting")
		}
	}
}

func TestPaletteActionWords(t *testing.T) {
	for query, want := range map[string]string{
		"split horizontally": "split_horizontal",
		"split vertically":   "split_vertical",
		"shortcut":           "prefix_keybinds",
	} {
		hits := FilterCommandPalette(GetCommandPaletteItems(), query)
		if len(hits) == 0 || hits[0].Bind != want {
			t.Errorf("%q should find %s first, got %s", query, want, paletteNames(hits))
		}
	}
}
