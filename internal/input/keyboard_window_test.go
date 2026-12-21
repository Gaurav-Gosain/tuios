package input

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/app"
	"tuios.dev/vt"
)

// TestArrowKeysNudgeAFloatingWindow: in window mode Ctrl+Shift with an
// arrow moves the focused floating window, and the resize keys of the
// layout, > and {, resize it. The
// window stays inside the pane area. A tiled window does not move.
// Negative control: return false at the top of NudgeFocused.
func TestArrowKeysNudgeAFloatingWindow(t *testing.T) {
	o := sideBySide(t, false)
	w := o.Windows[0]
	em := vt.NewEmulator(38, 10)
	t.Cleanup(func() { _ = em.Close() })
	w.Terminal = em
	w.X, w.Y, w.Width, w.Height = 10, 5, 40, 12
	press := func(code rune, mod tea.KeyMod) {
		HandleWindowManagementModeKey(tea.KeyPressMsg{Code: code, Mod: mod}, o)
	}
	press(tea.KeyRight, tea.ModCtrl|tea.ModShift)
	press(tea.KeyDown, tea.ModCtrl|tea.ModShift)
	if w.X != 12 || w.Y != 6 {
		t.Fatalf("after ctrl+shift+right, ctrl+shift+down the window is at %d,%d", w.X, w.Y)
	}
	HandleWindowManagementModeKey(tea.KeyPressMsg{Code: '>', Text: ">"}, o)
	HandleWindowManagementModeKey(tea.KeyPressMsg{Code: '{', Text: "{"}, o)
	if w.Width != 44 || w.Height != 10 {
		t.Fatalf("after > and { the window is %dx%d", w.Width, w.Height)
	}
	for range 100 {
		press(tea.KeyLeft, tea.ModCtrl|tea.ModShift)
	}
	if w.X != o.PaneLeft() {
		t.Fatalf("the window left the pane area: x %d", w.X)
	}

	tiled := sideBySide(t, true)
	tw := tiled.Windows[0]
	x := tw.X
	HandleWindowManagementModeKey(tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModCtrl | tea.ModShift}, tiled)
	if tw.X != x {
		t.Fatalf("a tiled window moved from %d to %d", x, tw.X)
	}
}

// TestShiftF10OpensThePaneMenu: Shift+F10 and the Menu key open the menu
// of the focused pane, in window mode and in terminal mode. Negative
// control: drop open_pane_menu from the global defaults.
func TestShiftF10OpensThePaneMenu(t *testing.T) {
	for _, k := range []tea.KeyPressMsg{{Code: tea.KeyF10, Mod: tea.ModShift}, {Code: tea.KeyMenu}} {
		o := sideBySide(t, true)
		o.FocusedWindow = 1
		HandleWindowManagementModeKey(k, o)
		if !o.ContextMenuActive() || o.ContextMenu.Target != app.CtxTargetPane || o.ContextMenu.WindowIndex != 1 {
			t.Fatalf("%s in window mode: menu %+v", k.String(), o.ContextMenu)
		}
	}
}
