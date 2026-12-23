package input

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/app"
)

// TestJumpAskTakesTheKeysOfWhatItCovers: the question about another session is
// drawn over an open dialog. Its keys must not go to the dialog below it.
func TestJumpAskTakesTheKeysOfWhatItCovers(t *testing.T) {
	for name, open := range map[string]func(o *app.OS){
		"close session": func(o *app.OS) { o.ShowSessionClose = true },
		"quit":          func(o *app.OS) { o.ShowQuitMenu = true },
		"accent":        func(o *app.OS) { o.ShowAccentPicker = true },
	} {
		o := ctxOS(t)
		open(o)
		o.OpenJumpAskForTest("beta", "main")
		HandleKeyPress(tea.KeyPressMsg{Code: tea.KeyEscape}, o)
		if o.JumpAskOpen() {
			t.Errorf("%s: esc went to the dialog below the question", name)
		}
		if !o.ShowSessionClose && !o.ShowQuitMenu && !o.ShowAccentPicker {
			t.Errorf("%s: esc closed the dialog below the question", name)
		}
	}
}
