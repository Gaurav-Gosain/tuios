package tuie2e

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestCopyModeMarks sets a mark with m a on a word 40 rows above the end of
// the output, moves away, and jumps back with ` a and ' a. Each jump selects
// from the cursor and compares the copy whole.
//
// How this could pass wrongly, written down first:
//   - The jump could go to the start of the line and not to the column of
//     the mark. The copy after the jump is the word "one", and the line
//     starts with "alpha".
//   - The mark could hold a row of the view, which scrolls. Mark a is set
//     40 rows above mark b, and each jump scrolls the view.
//   - The mark could be lost when copy mode ends. Copy mode is left and
//     entered again before the last jump.
//   - The search that finds the line could match the typed command. The
//     command splits the word alpha with two quote marks.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md): with the binary of the
// parent commit, the test fails at "keybinds list does not have
// copy_mode_set_mark". With a jump that does not move, it fails at
// "` a after G".
func TestCopyModeMarks(t *testing.T) {
	base := t.TempDir()
	writeConfig(t, base, copyCursorConfig)
	out := &lockedBuffer{}
	opts := copyColorOpts
	opts.out = out
	term := startIn(t, base, opts)
	waitBoot(t, term)
	newWindow(t, term)
	enterTerminalMode(t, term)
	runInShell(t, term, "echo 'alp''ha one'; seq -f 'row-%g' 1 40; echo 'rea''dy'", "ready", shellTimeout)

	list, err := tuiosCLI(t, base, "keybinds", "list")
	if err != nil {
		t.Fatalf("keybinds list: %v\n%s", err, list)
	}
	for _, want := range []string{"copy_mode_set_mark", "copy_mode_jump_mark"} {
		if !strings.Contains(list, want) {
			t.Fatalf("ASSERTION: keybinds list does not have %s\n%s", want, list)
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

	enterCopyModeHere(t, term, "copy mode from the leader")
	sendEach(t, term, "/", "alpha one", tuitest.Enter, "w", "m", "a")
	if err := term.WaitForText("Set mark a.", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: m a did not say that it set the mark: %v\n%s", err, term.Snapshot())
	}
	sendEach(t, term, "/", "ready", tuitest.Enter, "m", "b", "G")
	copies("` a after G", "one", "`", "a", "v", "e", "y")
	saveCockpitFrames(t, term, "copy-marks")
	copies("' b after g g", "ready", "g", "g", "'", "b", "V", "y")

	sendEach(t, term, "'", "z")
	if err := term.WaitForText("Mark z is not set.", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: a jump to a mark that is not set said nothing: %v\n%s", err, term.Snapshot())
	}

	sendEach(t, term, "q")
	waitCopyModeLeft(t, term, "q")
	enterCopyModeHere(t, term, "copy mode again")
	copies("' a in copy mode again", "one", "'", "a", "v", "e", "y")
	alive(t, term, "after the marks")
}
