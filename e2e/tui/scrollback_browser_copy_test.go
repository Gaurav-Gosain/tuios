package tuie2e

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestScrollbackBrowserIsCopyMode drives the output view of the scrollback
// browser with the keys and the mouse of pane copy mode, and reads each copy
// from the clipboard: a block selection, a backward search, o, enter that
// copies and leaves, a copy pipe, the paste buffers, a line wider than the
// view, a double click, a triple click and a drag. The artifacts are the
// frames scrollback-copy-block, scrollback-copy-search and
// scrollback-copy-drag.
//
// How this could pass wrongly, written down first:
//   - A copy could be an older one. Each step counts the clipboard writes
//     before its keys and takes exactly one new write.
//   - V y could copy a row for a reason the old view also had. It is the
//     first step only, to prove the view is open on the output.
//   - The wide line could fit the view, so that no row of the view wraps.
//     The pane is tiled to the width of the screen, and the copy must hold
//     a row of the pane that is wider than the row the view shows. The
//     browser reads the output as the rows of the pane, so the copy has a
//     newline where the pane wrapped, and none where the view wrapped.
//   - A triple click could copy the word of its second click and pass on a
//     substring. The copy is compared whole.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md): on main the test fails
// at "a block selection".
func TestScrollbackBrowserIsCopyMode(t *testing.T) {
	const session = "sbcopy"
	base := t.TempDir()
	killDaemon(t, base)
	writeConfig(t, base, "[appearance]\nborder_style = \"rounded\"\n\n[[keybindings.copy_pipe]]\nkey = \"p\"\ncommand = \"tr a-z A-Z\"\ndescription = \"upper\"\n")
	if o, err := tuiosCLI(t, base, "new", session, "--detach"); err != nil {
		t.Fatalf("create %s: %v: %s", session, err, o)
	}
	out := &lockedBuffer{}
	term := startIn(t, base, startOpts{out: out, env: truecolor, args: []string{"attach", session}})
	if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 1 }, bootTimeout); err != nil {
		t.Fatalf("client never attached: %v\n%s", err, term.Snapshot())
	}
	sendKeys(t, term, tuitest.Alt(tuitest.Esc))
	waitWindowMode(t, term)
	enableTiling(t, term)
	enterTerminalMode(t, term)
	long := "LONG" + strings.Repeat("0", 300) + "Z"
	runInShell(t, term, `printf '\033]133;A\007$ \033]133;B\007rows\n\033]133;C\007'; printf 'alpha one two\nbeta (three) four\ngamma five six\n'; printf 'LONG%0300dZ\n' 0; seq -f 'row-%g' 1 60; printf '\033]133;D;0\007'`, "row-60", shellTimeout)
	sendKeys(t, term, tuitest.Ctrl('b'), "s")
	if err := term.WaitForText(browserTitle, uiTimeout); err != nil {
		t.Fatalf("the scrollback browser did not open: %v\n%s", err, term.Snapshot())
	}
	open := func(what string) {
		t.Helper()
		sendKeys(t, term, "l")
		if err := term.WaitForText(" OUTPUT ", uiTimeout); err != nil {
			t.Fatalf("%s: the output view did not open: %v\n%s", what, err, term.Snapshot())
		}
	}
	copies := func(what, want string, keys ...any) {
		t.Helper()
		from := len(clipboardWrites(out))
		sendEach(t, term, keys...)
		if got := rawWrite(t, term, out, from, "ASSERTION: "+what); got != want {
			t.Fatalf("ASSERTION: %s copied %q, want %q\n%s", what, got, want, term.Snapshot())
		}
	}

	open("l on the command")
	copies("V y on the first row", "alpha one two", "V", "y")

	sendEach(t, term, tuitest.Ctrl('v'), "l", "l", "j")
	saveCockpitFrames(t, term, "scrollback-copy-block")
	copies("a block selection", "alp\nbet", "y")

	sendEach(t, term, "G", "?", "beta", tuitest.Enter)
	saveCockpitFrames(t, term, "scrollback-copy-search")
	copies("a backward search, then v e y", "beta", "v", "e", "y")

	copies("o, which swaps the ends of the selection", " (three)", "0", "f", "(", "v", "f", ")", "o", "h", "y")

	copies("enter in a selection", "beta (three) four", "V", tuitest.Enter)
	if err := term.WaitFor(func(s tuitest.Screen) bool { return !strings.Contains(s.Text(), " OUTPUT ") }, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: enter in a selection did not leave the output view\n%s", term.Snapshot())
	}
	waitUntil(t, "ASSERTION: the paste buffers hold the copy that enter made", uiTimeout, func() (bool, string) {
		l := listBuffers(t, base)
		for _, b := range l.Buffers {
			if strings.Contains(b.Sample, "beta (three) four") {
				return true, ""
			}
		}
		return false, term.Snapshot()
	})

	open("l after enter")
	sendEach(t, term, "g", "g", "V")
	from := len(clipboardWrites(out))
	sendEach(t, term, "p")
	if got := pipeWrite(t, term, out, from, "ASSERTION: a copy pipe"); got != "ALPHA ONE TWO" {
		t.Fatalf("ASSERTION: a copy pipe copied %q, want %q\n%s", got, "ALPHA ONE TWO", term.Snapshot())
	}

	copies("a character past the width of the view", "Z", "/", "Z", tuitest.Enter, "v", "y")
	sendEach(t, term, "g", "g", "/", "LONG", tuitest.Enter)
	shown := 0
	for _, ln := range strings.Split(term.Screen().Text(), "\n") {
		if i := strings.Index(ln, "LONG0"); i >= 0 {
			rest := ln[i+len("LONG"):]
			shown = len("LONG") + len(rest) - len(strings.TrimLeft(rest, "0"))
		}
	}
	from = len(clipboardWrites(out))
	sendEach(t, term, "v", "/", "Z", tuitest.Enter, "y")
	wide := strings.Split(rawWrite(t, term, out, from, "ASSERTION: a line wider than the view"), "\n")
	if strings.Join(wide, "") != long || shown == 0 || len(wide[0]) <= shown {
		t.Fatalf("ASSERTION: a line wider than the view copied rows of %d cells where the view shows %d, want the rows of the pane, each wider than the view: %q\n%s", len(wide[0]), shown, wide, term.Snapshot())
	}

	sendEach(t, term, "g", "g")
	col, row := mustFind(t, term, "gamma five six")
	from = len(clipboardWrites(out))
	clickAt(t, term, col+1, row, 2)
	if got := rawWrite(t, term, out, from, "ASSERTION: a double click"); got != "gamma" {
		t.Fatalf("ASSERTION: a double click copied %q, want %q\n%s", got, "gamma", term.Snapshot())
	}
	col, row = mustFind(t, term, "beta (three) four")
	from = len(clipboardWrites(out))
	clickAt(t, term, col+1, row, 3)
	if got := rawWrite(t, term, out, from, "ASSERTION: a triple click"); got != "beta (three) four" {
		t.Fatalf("ASSERTION: a triple click copied %q, want %q\n%s", got, "beta (three) four", term.Snapshot())
	}
	col, row = mustFind(t, term, "alpha one two")
	from = len(clipboardWrites(out))
	dragSelect(t, term, col+6, col+8, row)
	saveCockpitFrames(t, term, "scrollback-copy-drag")
	if got := rawWrite(t, term, out, from, "ASSERTION: a drag"); got != "one" {
		t.Fatalf("ASSERTION: a drag copied %q, want %q\n%s", got, "one", term.Snapshot())
	}
	alive(t, term, "after copy mode in the scrollback browser")
}
