package tuie2e

import (
	"regexp"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

const copyRebindConfig = copyCursorConfig + `
[keybindings.copy_mode]
copy_mode_select_line = ["x"]
copy_mode_yank = ["ctrl+y"]
copy_mode_search_backward = ["ctrl+r"]
copy_mode_cancel = ["z"]
`

// TestCopyModeCommandKeysRebind gives the keys that select, copy, search and
// leave copy mode other keys in [keybindings.copy_mode]. The new keys work in
// a pane and in the scrollback browser. The old keys do nothing. The legend
// and `tuios keybinds list` show the new keys.
//
// How this could pass wrongly, written down first:
//   - The new key could be a key that copy mode already has. x, ctrl+y,
//     ctrl+r and z are no copy mode keys by default.
//   - The old key could still work and the test not see it. V is pressed
//     first and the view must not show VISUAL LINE. y is pressed in a
//     selection and the clipboard must stay as it is. q is pressed and copy
//     mode must stay on.
//   - A copy could be an older one. Each step counts the clipboard writes
//     before its keys.
//
// A line selection shows the "jk extend" hint in the legend of a pane, and
// the VISUAL LINE badge in the browser. A character selection shows "hjkl
// extend".
//
// NEGATIVE CONTROL (e2e/tui/NEGATIVE_CONTROLS.md): with the binary of the
// parent commit, the test fails at "keybinds list does not have
// copy_mode_select_block".
func TestCopyModeCommandKeysRebind(t *testing.T) {
	base := t.TempDir()
	writeConfig(t, base, copyRebindConfig)
	out := &lockedBuffer{}
	opts := copyColorOpts
	opts.out = out
	term := startIn(t, base, opts)
	waitBoot(t, term)
	newWindow(t, term)
	enterTerminalMode(t, term)
	runInShell(t, term, "printf '\\033]133;A\\007$ \\033]133;B\\007rows\\n\\033]133;C\\007'; echo 'nee''dle one'; echo 'second row'; echo 'last row'; printf '\\033]133;D;0\\007'; echo 'rea''dy'", "ready", shellTimeout)

	list, err := tuiosCLI(t, base, "keybinds", "list")
	if err != nil {
		t.Fatalf("keybinds list: %v\n%s", err, list)
	}
	for _, want := range []string{"copy_mode_select_line", "copy_mode_yank", "copy_mode_search_backward", "copy_mode_cancel", "copy_mode_select_block"} {
		if !strings.Contains(list, want) {
			t.Fatalf("ASSERTION: keybinds list does not have %s\n%s", want, list)
		}
	}

	lineSel := regexp.MustCompile(`(^|[^l])jk[\s\x{a0}]+extend`)
	lineSelected := func(s tuitest.Screen) bool {
		text := s.Text()
		return strings.Contains(text, "VISUAL LINE") || lineSel.MatchString(text)
	}
	selectAndCopy := func(where, want string) {
		t.Helper()
		sendEach(t, term, "V")
		_ = term.WaitStable(uiTimeout)
		if lineSelected(term.Screen()) {
			t.Fatalf("ASSERTION: %s: V selected a line, and V has no action now\n%s", where, term.Snapshot())
		}
		sendEach(t, term, "x")
		if err := term.WaitFor(lineSelected, uiTimeout); err != nil {
			t.Fatalf("ASSERTION: %s: x did not select a line: %v\n%s", where, err, term.Snapshot())
		}
		if err := term.WaitForText("ctrl+y", uiTimeout); err != nil {
			t.Fatalf("ASSERTION: %s: the legend does not name ctrl+y: %v\n%s", where, err, term.Snapshot())
		}
		from := len(clipboardWrites(out))
		sendEach(t, term, "y")
		_ = term.WaitStable(uiTimeout)
		if n := len(clipboardWrites(out)); n != from {
			t.Fatalf("ASSERTION: %s: y copied, and y has no action now\n%s", where, term.Snapshot())
		}
		sendEach(t, term, tuitest.Ctrl('y'))
		if got := rawWrite(t, term, out, from, "ASSERTION: "+where+": ctrl+y"); got != want {
			t.Fatalf("ASSERTION: %s: ctrl+y copied %q, want %q\n%s", where, got, want, term.Snapshot())
		}
	}

	enterCopyModeHere(t, term, "copy mode from the leader")
	sendEach(t, term, tuitest.Ctrl('r'), "needle", tuitest.Enter)
	if err := term.WaitForText("?needle (", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: ctrl+r did not search backward: %v\n%s", err, term.Snapshot())
	}
	saveCockpitFrames(t, term, "copy-rebind-pane")
	selectAndCopy("a pane", "needle one")
	sendEach(t, term, "q")
	_ = term.WaitStable(uiTimeout)
	if _, _, ok := copyCursorCell(term.Screen()); !ok {
		t.Fatalf("ASSERTION: q left copy mode, and q has no action now\n%s", term.Snapshot())
	}
	sendEach(t, term, "z")
	waitCopyModeLeft(t, term, "z")

	sendKeys(t, term, tuitest.Ctrl('b'), "s")
	if err := term.WaitForText(browserTitle, uiTimeout); err != nil {
		t.Fatalf("the scrollback browser did not open: %v\n%s", err, term.Snapshot())
	}
	sendKeys(t, term, "l")
	if err := term.WaitForText(" OUTPUT ", uiTimeout); err != nil {
		t.Fatalf("the output view did not open: %v\n%s", err, term.Snapshot())
	}
	selectAndCopy("the scrollback browser", "needle one")
	saveCockpitFrames(t, term, "copy-rebind-browser")
	sendEach(t, term, "z")
	if err := term.WaitFor(func(s tuitest.Screen) bool { return !strings.Contains(s.Text(), " OUTPUT ") }, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: z did not leave the output view\n%s", term.Snapshot())
	}
	alive(t, term, "after copy mode with other keys")
}
