package input

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// TestTheKeyAfterADialogReachesThePane: a letter and a paste go to the pane as
// soon as a dialog closed. The key that closed it does not, and a letter that
// the person pressed while the answer was on its way does not change that. After
// the pane got a letter, the same key is a new press.
func TestTheKeyAfterADialogReachesThePane(t *testing.T) {
	enter, letter := tea.KeyPressMsg{Code: tea.KeyEnter}, tea.KeyPressMsg{Code: 'a', Text: "a"}
	t.Run("letter", func(t *testing.T) {
		o, sent := pasteHarness(t, false)
		o.OpenQuitMenu()
		o.SettleDialogForTest()
		HandleInput(tea.KeyPressMsg{Code: tea.KeyDown}, o)
		HandleInput(enter, o)
		if o.ShowQuitMenu {
			t.Fatal("Cancel did not close the quit menu")
		}
		HandleInput(enter, o)
		HandleInput(letter, o)
		if got := sent.String(); got != "a" {
			t.Errorf("the pane got %q, want %q", got, "a")
		}
	})
	t.Run("paste", func(t *testing.T) {
		o, sent := pasteHarness(t, true)
		o.OpenQuitMenu()
		o.SettleDialogForTest()
		HandleInput(tea.KeyPressMsg{Code: tea.KeyEscape}, o)
		if o.ShowQuitMenu {
			t.Fatal("Escape did not close the quit menu")
		}
		HandleInput(tea.PasteMsg{Content: "echo hello"}, o)
		if !strings.Contains(sent.String(), "echo hello") {
			t.Errorf("the pane got %q, want the paste", sent.String())
		}
	})
	t.Run("paste into an open dialog", func(t *testing.T) {
		o, sent := pasteHarness(t, true)
		o.OpenJumpAskForTest("beta", "main")
		HandleInput(tea.PasteMsg{Content: "echo hello\n"}, o)
		if sent.Len() != 0 {
			t.Errorf("the pane got %q from below the question", sent.String())
		}
	})
	t.Run("after the reply", func(t *testing.T) {
		o, sent := pasteHarness(t, false)
		o.SetSessionSwitchHookForTest(func(string, string) error { return nil })
		o.OpenJumpAskForTest("beta", "main")
		HandleInput(tea.KeyPressMsg{Code: tea.KeyDown}, o)
		_, cmd := HandleInput(enter, o)
		if !o.JumpAskOpen() {
			t.Fatal("the question closed before the reply")
		}
		HandleInput(letter, o)
		if cmd != nil {
			o.Update(cmd())
		}
		if o.JumpAskOpen() {
			t.Fatal("the question stayed after the reply")
		}
		HandleInput(enter, o)
		HandleInput(letter, o)
		HandleInput(enter, o)
		if got := sent.String(); got != "a\r" {
			t.Errorf("the pane got %q, want %q", got, "a\r")
		}
	})
}
