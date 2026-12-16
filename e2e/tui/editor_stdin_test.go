package tuie2e

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

const readingEditor = `#!/bin/sh
dir=%DIR%
if [ -t 0 ]; then in=terminal; else in=not-a-terminal; fi
printf '%s' "$in" > "$dir/stdin"
echo EDITOR""READY
IFS= read -r line
printf '%s' "$line" > "$dir/typed"
`

// TestAnEditorReadsTheRealTerminal runs an editor from copy mode. The editor
// must read the client's terminal itself, get the keys typed while it runs,
// and leave keys and pastes working in tuios after it exits.
func TestAnEditorReadsTheRealTerminal(t *testing.T) {
	base := t.TempDir()
	rec := t.TempDir()
	editor := filepath.Join(t.TempDir(), "vim")
	if err := os.WriteFile(editor, []byte(strings.ReplaceAll(readingEditor, "%DIR%", rec)), 0o755); err != nil {
		t.Fatal(err)
	}
	writeConfig(t, base, copyCursorConfig)
	term := startIn(t, base, startOpts{env: append(slices.Clone(copyColorOpts.env), "EDITOR="+editor, "VISUAL=")})
	waitBoot(t, term)
	newWindow(t, term)
	enterTerminalMode(t, term)
	runInShell(t, term, "echo row-$((40+2))", "row-42", shellTimeout)

	copySearch(t, term, "row-42", lastRowWith(term.Screen(), "row-42"))
	if err := term.SendKeys(tuitest.Ctrl('g')); err != nil {
		t.Fatalf("send ctrl+g: %v", err)
	}
	if err := term.WaitForText("EDITORREADY", uiTimeout); err != nil {
		t.Fatalf("ctrl+g in copy mode did not run the editor: %v\n%s", err, term.Snapshot())
	}
	if err := term.SendKeys("typed-in-editor", tuitest.Enter); err != nil {
		t.Fatalf("type into the editor: %v", err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return !strings.Contains(s.Text(), "EDITORREADY")
	}, uiTimeout); err != nil {
		t.Fatalf("tuios did not come back after the editor: %v\n%s", err, term.Snapshot())
	}
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(rec, name))
		if err != nil {
			t.Fatalf("the editor did not record %s: %v", name, err)
		}
		return string(b)
	}
	if got := read("stdin"); got != "terminal" && !simOn {
		t.Errorf("the editor's stdin is %s, want the client's terminal", got)
	}
	if got := read("typed"); got != "typed-in-editor" {
		t.Fatalf("the editor read %q, want the keys typed while it ran", got)
	}

	if err := term.SendKeys(tuitest.Esc); err != nil {
		t.Fatalf("send esc: %v", err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		_, _, ok := copyCursorCell(s)
		return !ok
	}, uiTimeout); err != nil {
		t.Fatalf("esc did not leave copy mode after the editor\n%s", term.Snapshot())
	}
	runInShell(t, term, "echo after-$((1+1))", "after-2", shellTimeout)
	if err := term.Paste("echo pasted-$((2+2))"); err != nil {
		t.Fatalf("paste: %v", err)
	}
	if err := term.SendKeys(tuitest.Enter); err != nil {
		t.Fatalf("send enter: %v", err)
	}
	if err := term.WaitForText("pasted-4", shellTimeout); err != nil {
		t.Fatalf("a paste after the editor did not reach the shell: %v\n%s", err, term.Snapshot())
	}
	saveFrame(t, term, "editor-stdin-after")
}
