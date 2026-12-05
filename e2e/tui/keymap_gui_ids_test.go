package tuie2e

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// TestGUIMenuIDTakesItsAction is step K2 of the one keymap. guios names its
// menu commands with ids such as pane.split.right, and config.toml accepts
// that id as another name for the action it runs. A key written under the id
// in [keybindings.gui] lands on the action, so guios and the TUI read one
// table.
//
// How this could pass wrongly, written down first:
//   - The id could be kept as an action of its own. The list must show the
//     key on split_vertical, and the default key must be gone.
//   - The id could reach the action in one scope only. The window-mode table
//     takes the id too, and its row must show the key.
//
// Negative control (NEGATIVE_CONTROLS.md): in CanonicalAction, drop the
// GUIMenuIDs case. The list then keeps ctrl+shift+d on split_vertical, and
// this fails at the first check.
func TestGUIMenuIDTakesItsAction(t *testing.T) {
	base := t.TempDir()
	writeConfig(t, base, "[keybindings.gui]\n\"pane.split.right\" = [\"ctrl+alt+v\"]\n\n[keybindings.window_management]\n\"pane.zoom\" = [\"Z\"]\n")
	env := []string{knob("platform=linux")}
	rows := keymapRows(t, base, env)
	if got := keymapKeys(rows, "gui", "split_vertical"); !slices.Equal(got, []string{"ctrl+alt+v"}) {
		t.Errorf("split_vertical in the gui table shows %v, want [ctrl+alt+v]", got)
	}
	if got := keymapKeys(rows, "gui", "pane.split.right"); got != nil {
		t.Errorf("the menu id shows as an action of its own with %v", got)
	}
	found := false
	for _, r := range rows {
		if r.Scope != "gui" && r.Action == "toggle_zoom" && slices.Contains(r.Keys, "Z") {
			found = true
		}
	}
	if !found {
		t.Errorf("no window-mode row shows Z on toggle_zoom")
	}
	saveText(t, "gui-menu-id-list", keymapDump(rows))
}

func keymapDump(rows []keymapRow) string {
	var b strings.Builder
	for _, r := range rows {
		fmt.Fprintf(&b, "%s %s %s\n", r.Scope, r.Action, strings.Join(r.Keys, " "))
	}
	return b.String()
}
