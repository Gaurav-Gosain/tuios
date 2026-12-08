package tuie2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

const overlayPipeConfig = `
[[keybindings.copy_pipe]]
key = "p"
command = "tr a-z A-Z"
description = "upper"

[[keybindings.copy_pipe]]
key = "P"
command = "tr a-z A-Z"
description = "upper and leave"
cancel = true
`

// TestCopyPipeInQuickLook selects two words inside a text file in the Files
// view and sends them to a copy pipe. The clipboard holds what the command
// wrote. A pipe with cancel leaves copy mode. A pipe key with no selection
// says so and copies nothing.
//
// How this could pass wrongly, written down first:
//   - The clipboard could hold the selection and not the output of the
//     command. The command changes the case, and the copy is compared whole.
//   - The pipe key could be a copy mode key that copies. p and P are no copy
//     mode keys.
//   - The pipe with cancel could leave copy mode for another reason. The
//     pipe without cancel runs first, and the selection keys work after it.
//
// NEGATIVE CONTROL (e2e/tui/NEGATIVE_CONTROLS.md): with the binary of the
// parent commit, the test fails at "a copy pipe in quick look: nothing
// reached the clipboard".
func TestCopyPipeInQuickLook(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "HOME", "project")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	text := "first line of the file\nalpha beta gamma delta\nthird line here\n"
	if err := os.WriteFile(filepath.Join(dir, "words.txt"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	writeConfig(t, base, overlayPipeConfig)
	out := &lockedBuffer{}
	term := startIn(t, base, startOpts{args: []string{"new", "qlpipe"}, cols: 160, rows: 44, out: out,
		env: []string{"TERM=xterm-256color", "COLORTERM=truecolor"}})
	waitBoot(t, term)
	newWindow(t, term)
	enterTerminalMode(t, term)
	runInShell(t, term, "cd "+dir+" && clear && printf '\\033]7;file://%s\\033\\\\%s\\n' \"$PWD\" lis\"\"ted", "listed", uiTimeout)

	sendKeys(t, term, tuitest.Ctrl('b'), "f")
	railLists(t, term, "Ctrl+B f did not open the view", []string{"this machine", "words.txt"}, nil)
	sendKeys(t, term, "/", "words", tuitest.Enter, " ")
	railLists(t, term, "space did not show words.txt", []string{"alpha beta gamma delta"}, nil)
	sendKeys(t, term, tuitest.Tab)
	railLists(t, term, "tab did not go inside the file", []string{"Inside the file"}, nil)
	sendEach(t, term, "j")
	railLists(t, term, "the header does not name the keys that select", []string{"v select"}, nil)

	from := len(clipboardWrites(out))
	sendEach(t, term, "v", "p")
	if got := pipeWrite(t, term, out, from, "ASSERTION: a copy pipe in quick look"); got != "A" {
		t.Fatalf("ASSERTION: a copy pipe in quick look copied %q, want %q\n%s", got, "A", term.Snapshot())
	}
	saveCockpitFrames(t, term, "copy-pipe-quick-look")

	from = len(clipboardWrites(out))
	sendEach(t, term, "p")
	if err := term.WaitForText("No text is selected.", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: a pipe key with no selection said nothing: %v\n%s", err, term.Snapshot())
	}
	if n := len(clipboardWrites(out)); n != from {
		t.Fatalf("ASSERTION: a pipe key with no selection wrote the clipboard %d times\n%s", n-from, term.Snapshot())
	}

	sendEach(t, term, "0", "v", "e", "e")
	railLists(t, term, "the header does not name the keys of the selection", []string{"y copy"}, []string{"v select"})
	from = len(clipboardWrites(out))
	sendEach(t, term, "P")
	if got := pipeWrite(t, term, out, from, "ASSERTION: a copy pipe with cancel in quick look"); got != "ALPHA BETA" {
		t.Fatalf("ASSERTION: a copy pipe with cancel in quick look copied %q, want %q\n%s", got, "ALPHA BETA", term.Snapshot())
	}
	railLists(t, term, "ASSERTION: a copy pipe with cancel did not leave copy mode", []string{"v select"}, []string{"y copy"})
	alive(t, term, "after copy pipes in quick look")
}

// TestCopyPipeInAgentsThread selects a wrapped paragraph in the thread of the
// agents view and sends it to a copy pipe. The command gets the paragraph as
// the agent wrote it, one line with no indent, the text that y copies.
//
// How this could pass wrongly, written down first:
//   - The command could get the rows as the view wraps them. The copy is
//     compared whole with the paragraph in upper case, which has no newline.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md): with the binary of the
// parent commit, the test fails at "a copy pipe in the thread: nothing
// reached the clipboard". With the text function left out of the thread's
// overCopy, it fails at "a copy pipe in the thread copied".
func TestCopyPipeInAgentsThread(t *testing.T) {
	out := &lockedBuffer{}
	_, term := openCopyThread(t, overlayPipeConfig, out)
	sendKeys(t, term, tuitest.Ctrl('b'), "[")
	if err := term.WaitForText("Copy mode. v selects", uiTimeout); err != nil {
		t.Fatalf("copy mode did not start: %v\n%s", err, term.Snapshot())
	}
	const first, last = "gave up after the third", "from the server."
	sendKeys(t, term, "/")
	if err := term.Type(first); err != nil {
		t.Fatal(err)
	}
	sendKeys(t, term, tuitest.Enter)
	if err := term.WaitFor(func(s tuitest.Screen) bool { return strings.Contains(s.Text(), "/"+first+" (") }, uiTimeout); err != nil {
		t.Fatalf("the search did not end: %v\n%s", err, term.Snapshot())
	}
	s := term.Screen()
	r0, r1 := threadRowWith(s, first), threadRowWith(s, last)
	if r0 < 0 || r1 <= r0 {
		t.Fatalf("the paragraph does not wrap: rows %d and %d\n%s", r0, r1, term.Snapshot())
	}
	keys := []any{"V"}
	for range r1 - r0 {
		keys = append(keys, "j")
	}
	sendEach(t, term, keys...)
	from := len(clipboardWrites(out))
	sendEach(t, term, "p")
	want := strings.ToUpper(copyParagraph)
	if got := pipeWrite(t, term, out, from, "ASSERTION: a copy pipe in the thread"); got != want {
		t.Fatalf("ASSERTION: a copy pipe in the thread copied\n%q\nwant\n%q\n%s", got, want, term.Snapshot())
	}
	saveCockpitFrames(t, term, "copy-pipe-thread")
	alive(t, term, "after a copy pipe in the thread")
}
