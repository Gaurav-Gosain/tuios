package tuie2e

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestCopyModeJumpsToPrompts prints three prompts with OSC 133 marks, each
// above 30 rows of output, and moves between them in copy mode with [ and ].
// Each step selects the line under the cursor and compares the copy whole.
//
// How this could pass wrongly, written down first:
//   - The cursor could land on a row of output next to the prompt. The copy
//     is the whole line, and only a prompt line starts with "$ p-".
//   - The jump could work only inside the view. The prompts are 30 rows
//     apart, so the one before is above the view and copy mode must scroll.
//   - The search that puts the cursor on the last prompt could match the
//     typed command. The command holds "%s" and not "$ p-three".
//   - A count could be read as one jump. 2 ] from the first prompt must
//     reach the third.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md): with the binary of the
// parent commit, the test fails at "keybinds list does not have
// copy_mode_prompt_previous". With moveToPrompt returning at once, it fails
// at "[ from the third prompt".
func TestCopyModeJumpsToPrompts(t *testing.T) {
	base := t.TempDir()
	writeConfig(t, base, copyCursorConfig)
	out := &lockedBuffer{}
	opts := copyColorOpts
	opts.out = out
	term := startIn(t, base, opts)
	waitBoot(t, term)
	newWindow(t, term)
	enterTerminalMode(t, term)
	runInShell(t, term, "for p in one two three; do printf '\\033]133;A\\007$ %s\\n' p-$p; seq -f \"$p-%g\" 1 30; done; echo 'rea''dy'", "ready", shellTimeout)

	list, err := tuiosCLI(t, base, "keybinds", "list")
	if err != nil {
		t.Fatalf("keybinds list: %v\n%s", err, list)
	}
	for _, want := range []string{"copy_mode_prompt_previous", "copy_mode_prompt_next"} {
		if !strings.Contains(list, want) {
			t.Fatalf("ASSERTION: keybinds list does not have %s\n%s", want, list)
		}
	}

	copies := func(what, want string, keys ...any) {
		t.Helper()
		from := len(clipboardWrites(out))
		sendEach(t, term, keys...)
		sendEach(t, term, "V", "y")
		if got := rawWrite(t, term, out, from, "ASSERTION: "+what); got != want {
			t.Fatalf("ASSERTION: %s copied %q, want %q\n%s", what, got, want, term.Snapshot())
		}
	}

	enterCopyModeHere(t, term, "copy mode from the leader")
	copies("the search for the third prompt", "$ p-three", "/", "$ p-three", tuitest.Enter)
	copies("[ from the third prompt", "$ p-two", "[")
	copies("[ from the second prompt", "$ p-one", "[")
	saveCockpitFrames(t, term, "copy-prompt-jump")
	copies("2 ] from the first prompt", "$ p-three", "2", "]")
	copies("] from the third prompt", "$ p-three", "[", "]")
	alive(t, term, "after the prompt jumps")
}
