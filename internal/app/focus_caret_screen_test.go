package app_test

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/apptest"
	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func screenReaderFixture(t *testing.T) *apptest.Fixture {
	t.Helper()
	f := apptest.New(t, apptest.Panes(2), apptest.Settings(func(s *config.Settings) { s.ScreenReader = true }))
	f.Output("prompt$ ")
	return f
}

func caretRow(t *testing.T, f *apptest.Fixture) (int, string) {
	t.Helper()
	_, y, ok := f.Cursor()
	if !ok {
		t.Fatalf("the frame hides the cursor:\n%s", f.Text())
	}
	return y, f.Screen()[y]
}

// TestScreenReaderCaretFollowsPaletteRow: with appearance.screen_reader on,
// the cursor sits on the palette's selected row and moves with the arrow
// keys, so a screen reader reads the row that was selected. Negative control:
// drop Focus from the palette's row hits.
func TestScreenReaderCaretFollowsPaletteRow(t *testing.T) {
	f := screenReaderFixture(t)
	f.Action("command_palette")
	y0, row := caretRow(t, f)
	if !strings.Contains(row, "›") {
		t.Fatalf("the cursor is on row %d, not on the selected row: %q\n%s", y0, row, f.Text())
	}
	f.Keys("down")
	y1, row := caretRow(t, f)
	if y1 == y0 || !strings.Contains(row, "›") {
		t.Fatalf("after down the cursor is on row %d (was %d): %q\n%s", y1, y0, row, f.Text())
	}
}

// TestScreenReaderCaretOnSettingsRow: the settings page puts the cursor on
// its selected row too.
func TestScreenReaderCaretOnSettingsRow(t *testing.T) {
	f := screenReaderFixture(t)
	f.Action("open_settings")
	y0, _ := caretRow(t, f)
	f.Keys("down")
	y1, _ := caretRow(t, f)
	if y1 != y0+1 {
		t.Fatalf("down moved the cursor from row %d to row %d, want the next row\n%s", y0, y1, f.Text())
	}
}

// TestScreenReaderCaretOnFocusedTitle: in window mode the cursor is on the
// focused pane's title bar. Negative control: return nil from focusCaret
// outside terminal mode.
func TestScreenReaderCaretOnFocusedTitle(t *testing.T) {
	f := screenReaderFixture(t)
	f.Action("enter_window_mode")
	x, y, ok := f.Cursor()
	if !ok {
		t.Fatalf("window mode hides the cursor:\n%s", f.Text())
	}
	w := f.M.GetFocusedWindow()
	if w == nil {
		t.Fatal("no focused pane")
	}
	if y != w.Y || x < w.X || x >= w.X+w.Width {
		t.Fatalf("the cursor is at (%d,%d), want the title bar of the focused pane at row %d, columns %d-%d\n%s",
			x, y, w.Y, w.X, w.X+w.Width-1, f.Text())
	}
}

// TestNoScreenReaderNoCursorInPanels: with the option off and no frame writer
// to park a hidden cursor, an open panel still shows no cursor.
func TestNoScreenReaderNoCursorInPanels(t *testing.T) {
	f := apptest.New(t, apptest.Panes(2))
	f.Action("command_palette")
	if x, y, ok := f.Cursor(); ok {
		t.Fatalf("the palette shows a cursor at (%d,%d) with appearance.screen_reader off", x, y)
	}
}

// TestScreenReaderCaretFollowsMenuRow: the context menu puts the cursor on its
// selected row, the row marked with ›. Negative control: leave menuCaret nil
// in placeContextMenu.
func TestScreenReaderCaretFollowsMenuRow(t *testing.T) {
	f := screenReaderFixture(t)
	openMenu(f, 20, 10)
	if !f.M.ContextMenuActive() {
		t.Fatalf("no context menu is open:\n%s", f.Text())
	}
	marked := func() int {
		y := -1
		for i, row := range f.Screen() {
			if strings.Contains(row, "›") {
				if y >= 0 {
					t.Fatalf("two rows carry ›: %d and %d\n%s", y, i, f.Text())
				}
				y = i
			}
		}
		return y
	}
	want := marked()
	if y, _ := caretRow(t, f); want < 0 || y != want {
		t.Fatalf("the cursor is on row %d, the selected menu row is %d\n%s", y, want, f.Text())
	}
	f.Keys("down")
	want2 := marked()
	if y, _ := caretRow(t, f); want2 == want || y != want2 {
		t.Fatalf("after down the cursor is on row %d, the selected menu row is %d (was %d)\n%s", y, want2, want, f.Text())
	}
}

// TestScreenReaderCaretInRenameField: the rename dialog puts the cursor in its
// field, after the text, and moves it as the person types. Negative control:
// drop the Renaming branch from viewCursor.
func TestScreenReaderCaretInRenameField(t *testing.T) {
	f := screenReaderFixture(t)
	f.Action("rename_window")
	f.Keys("ctrl+u")
	f.Type("work")
	x0, y, ok := f.Cursor()
	if !ok {
		t.Fatalf("the rename dialog hides the cursor:\n%s", f.Text())
	}
	row := []rune(f.Screen()[y])
	if x0 < 4 || x0 > len(row) || string(row[x0-4:x0]) != "work" {
		t.Fatalf("the cursor is at (%d,%d), not after the typed name: %q\n%s", x0, y, string(row), f.Text())
	}
	f.Type("s")
	if x1, _, _ := f.Cursor(); x1 != x0+1 {
		t.Fatalf("typing moved the cursor from column %d to %d, want %d", x0, x1, x0+1)
	}
}
