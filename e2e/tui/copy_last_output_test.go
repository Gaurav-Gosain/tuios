package tuie2e

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
	"tuios.dev/shot"
)

const copyLastRC = markedRC + "echo BASH$((40+2))READY\n"

// TestCopyLastCommandOutput drives copy_last_output, the action that copies
// what the last finished command printed, by its default key (prefix y) and
// by its command palette row. The clipboard is read off the wire, as the OSC
// 52 write the host terminal gets.
//
// How this could pass wrongly, written down first:
//   - The action could copy the whole screen or the scrollback. The pane runs
//     two commands, and the write must be exactly the lines of the second
//     one: no FIRSTX, no prompt and no command line.
//   - It could copy the command that ran first, not the last one. The
//     palette run comes after a third command, and must copy only its line.
//   - The toast could show a count that is not the line count. The key run
//     copies 3 lines and the palette run 1 line, and the toast must say each.
//   - A pane with no OSC 133 marks could copy the screen as a fallback. The
//     plain /bin/sh pane must write nothing and show the shell integration
//     toast.
//   - The daemon path and the standalone path read the text in different
//     places. Both run.
//
// NEGATIVE CONTROL: with the default y binding cut, the key step writes
// nothing. With lastFinishedCommand made to return the oldest command, the
// key step writes FIRSTX. See NEGATIVE_CONTROLS.md.
func TestCopyLastCommandOutput(t *testing.T) {
	for _, daemon := range []bool{false, true} {
		t.Run(map[bool]string{false: "standalone", true: "daemon"}[daemon], func(t *testing.T) {
			rcDir := t.TempDir()
			rc := filepath.Join(rcDir, "markedrc")
			if err := os.WriteFile(rc, []byte(copyLastRC), 0o644); err != nil {
				t.Fatal(err)
			}
			out := &lockedBuffer{}
			term, _ := start(t, startOpts{cols: 120, rows: 36, daemonDefault: daemon, out: out})
			art := artifactDir(t)
			t.Cleanup(func() {
				if t.Failed() {
					copyLastFrame(t, term, art, "failed")
				}
			})
			waitBoot(t, term)
			newWindow(t, term)
			waitWindowCount(t, term, 1, "opening the marked shell")
			enterTerminalMode(t, term)
			runInShell(t, term, "exec bash --noprofile --rcfile "+rc+" -i", "BASH42READY", uiTimeout)
			runInShell(t, term, "printf 'FIRST%s\\n' X", "FIRSTX", uiTimeout)
			runInShell(t, term, "printf 'LAST%d\\n' 1 2 3", "LAST3", uiTimeout)

			from := len(clipboardWrites(out))
			leaderKey(t, term, "y")
			waitClipboardSequence(t, term, out, from, "LAST1\nLAST2\nLAST3")
			if err := term.WaitForText("Copied 3 lines", uiTimeout); err != nil {
				t.Fatalf("no toast with the line count after prefix y: %v\n%s", err, term.Snapshot())
			}
			copyLastFrame(t, term, art, "key-copied")

			runInShell(t, term, "printf 'NEW%s\\n' Y", "NEWY", uiTimeout)
			from = len(clipboardWrites(out))
			if err := term.SendKeys(legacyCtrlP); err != nil {
				t.Fatalf("send ctrl+p: %v", err)
			}
			waitPaletteOpen(t, term, "to copy the last command output")
			if err := term.SendKeys("copy the last command output"); err != nil {
				t.Fatalf("type the palette query: %v", err)
			}
			waitForAll(t, term, uiTimeout, "the palette row", "copy the last command output", "Copy the last command output")
			copyLastFrame(t, term, art, "palette-row")
			if err := term.SendKeys(tuitest.Enter); err != nil {
				t.Fatalf("send enter: %v", err)
			}
			waitPaletteClosed(t, term, "after running the row")
			waitClipboardSequence(t, term, out, from, "NEWY")
			if err := term.WaitForText("Copied 1 line ", uiTimeout); err != nil {
				t.Fatalf("no toast with one line after the palette run: %v\n%s", err, term.Snapshot())
			}

			leaveTerminalMode(t, term)
			newWindow(t, term)
			waitWindowCount(t, term, 2, "opening the plain shell")
			enterTerminalMode(t, term)
			runInShell(t, term, "echo PLAIN$((1+1))", "PLAIN2", uiTimeout)
			from = len(clipboardWrites(out))
			leaderKey(t, term, "y")
			if err := term.WaitForText("shell integration", uiTimeout); err != nil {
				t.Fatalf("no shell integration toast on a pane with no marks: %v\n%s", err, term.Snapshot())
			}
			copyLastFrame(t, term, art, "no-marks")
			stayTrue(t, "a pane with no marks writes nothing to the clipboard", clipboardSettle, func() (bool, string) {
				got := clipboardSince(out, from)
				return len(got) == 0, fmt.Sprintf("%q", got)
			})
			alive(t, term, "after copying the last command output")
		})
	}
}

func copyLastFrame(t *testing.T, term *tuitest.Terminal, dir, name string) {
	t.Helper()
	saveArtifact(t, term, dir, name)
	savePNG(t, term.Screen(), shot.XTermPalette(), dir, name)
}
