package tuie2e

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestCopyModeAppendsToTheLastBuffer copies one line with V y, then adds a
// second line to the same paste buffer with V a. The clipboard gets the two
// lines, and no new buffer is made.
//
// How this could pass wrongly, written down first:
//   - a could copy only the new line. The clipboard is compared whole with
//     both lines.
//   - a could make a new buffer that holds both lines. The count of buffers
//     must stay the same, and the newest buffer must keep its name.
//   - The two lines could run together. A line selection added to a buffer
//     with no newline at its end goes on a new line.
//   - a with no selection could copy the cursor line. It must say that no
//     text is selected and write nothing.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md): with the binary of the
// parent commit, the test fails at "keybinds list does not have
// copy_mode_append". With the newest buffer left out of the append, it
// fails at "V a on the second line".
func TestCopyModeAppendsToTheLastBuffer(t *testing.T) {
	const session = "cmappend"
	base := t.TempDir()
	killDaemon(t, base)
	writeConfig(t, base, copyCursorConfig)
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
	enterTerminalMode(t, term)
	runInShell(t, term, "echo 'fir''st part'; echo 'sec''ond part'; echo 'rea''dy'", "ready", shellTimeout)

	list, err := tuiosCLI(t, base, "keybinds", "list")
	if err != nil {
		t.Fatalf("keybinds list: %v\n%s", err, list)
	}
	if !strings.Contains(list, "copy_mode_append") {
		t.Fatalf("ASSERTION: keybinds list does not have copy_mode_append\n%s", list)
	}

	copies := func(what, want string, keys ...any) {
		t.Helper()
		from := len(clipboardWrites(out))
		sendEach(t, term, keys...)
		if got := rawWrite(t, term, out, from, "ASSERTION: "+what); got != want {
			t.Fatalf("ASSERTION: %s copied %q, want %q\n%s", what, got, want, term.Snapshot())
		}
	}

	enterCopyModeHere(t, term, "copy mode from the leader")
	copies("V y on the first line", "first part", "/", "first part", tuitest.Enter, "V", "y")
	var before pbListing
	waitUntil(t, "the paste buffers hold the first line", uiTimeout, func() (bool, string) {
		before = listBuffers(t, base)
		return len(before.Buffers) > 0 && before.Buffers[0].Sample == "first part", term.Snapshot()
	})

	from := len(clipboardWrites(out))
	sendEach(t, term, "a")
	if err := term.WaitForText("No text is selected.", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: a with no selection said nothing: %v\n%s", err, term.Snapshot())
	}
	if n := len(clipboardWrites(out)); n != from {
		t.Fatalf("ASSERTION: a with no selection wrote the clipboard %d times\n%s", n-from, term.Snapshot())
	}

	copies("V a on the second line", "first part\nsecond part", "/", "second part", tuitest.Enter, "V", "a")
	saveCockpitFrames(t, term, "copy-append")
	waitUntil(t, "ASSERTION: the newest buffer holds both lines", uiTimeout, func() (bool, string) {
		after := listBuffers(t, base)
		ok := len(after.Buffers) == len(before.Buffers) && after.Buffers[0].Name == before.Buffers[0].Name &&
			strings.Contains(after.Buffers[0].Sample, "first part") && strings.Contains(after.Buffers[0].Sample, "second part")
		return ok, term.Snapshot()
	})
	alive(t, term, "after the append")
}
