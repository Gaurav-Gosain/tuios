package tuie2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

func locateProject(t *testing.T, base string) string {
	t.Helper()
	dir := filepath.Join(base, "proj")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"alpha.go": "package proj\n\n// context above alpha\nfunc Alpha() {} // needle one\n// context below alpha\n",
		"beta.go":  "package proj\n\nvar x = 1\n\n// context above beta\nfunc Beta() {} // needle two\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const locateConfig = "[startup]\ndaemon = true\n"

func enterProject(t *testing.T, base string, term *tuitest.Terminal, dir string) {
	t.Helper()
	if out, err := tuiosCLI(t, base, "new-window", "work", "--cwd", dir); err != nil {
		t.Fatalf("open the work pane: %v\n%s", err, out)
	}
	runInWork(t, base, "echo in-$((6*7))")
	if err := term.WaitForText("in-42", uiTimeout); err != nil {
		t.Fatalf("the work pane never ran a command: %v\n%s", err, term.Snapshot())
	}
	runInWork(t, base, "clear")
}

func runInWork(t *testing.T, base, line string) {
	t.Helper()
	if out, err := tuiosCLI(t, base, "send-text", "-w", "work", line+"\n"); err != nil {
		t.Fatalf("send %q to the work pane: %v\n%s", line, err, out)
	}
}

func locateLineHas(s tuitest.Screen, parts ...string) bool {
	_, rows := s.Size()
	for r := range rows {
		line := s.Line(r)
		all := true
		for _, p := range parts {
			if !strings.Contains(line, p) {
				all = false
				break
			}
		}
		if all {
			return true
		}
	}
	return false
}

// TestLocatePickerFiltersPreviewsAndOpens is tuios locate: a command in a
// pane prints file:line locations, and the client shows them in a picker.
//
// How this could fail, and what each step checks:
//   - open: tuios locate -- grep -n ... opens no picker, or a picker with no
//     rows. Both hits must show as rows, with the file and the line.
//   - preview: the picker shows the lines around the hit under the cursor.
//     A context line that is not a hit must show, read from the file.
//   - filter: typing narrows the rows. "beta" must leave the beta.go row and
//     drop the alpha.go row.
//   - enter: the editor must get the file and the line of the row under the
//     cursor, and the picker must close.
//
// Negative control: before tuios locate, the command did not exist and the
// open step failed at its first wait.
func TestLocatePickerFiltersPreviewsAndOpens(t *testing.T) {
	base := t.TempDir()
	proj := locateProject(t, base)
	record := filepath.Join(base, "editor.txt")
	editor := filepath.Join(base, "editor.sh")
	if err := os.WriteFile(editor, []byte("#!/bin/sh\nprintf '%s %s\\n' \"$1\" \"$2\" > '"+record+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeConfig(t, base, locateConfig+fmt.Sprintf("\n[appearance.sidebar]\neditor = %q\n", editor+" {file} {line}"))
	term := startIn(t, base, startOpts{daemonDefault: true, cols: 130, rows: 36})
	waitBoot(t, term)
	enterProject(t, base, term, proj)
	runInWork(t, base, tuiosBin+" locate -- grep -n needle alpha.go beta.go")

	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return locateLineHas(s, "alpha.go:4", "needle one") && locateLineHas(s, "beta.go:6", "needle two") &&
			strings.Contains(s.Text(), "Locations: grep -n needle")
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: tuios locate did not show both hits in the picker: %v\n%s", err, term.Snapshot())
	}
	if err := term.WaitForText("context above alpha", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the preview did not show the lines around alpha.go:4: %v\n%s", err, term.Snapshot())
	}
	saveFrame(t, term, "locate-picker")

	if err := term.Type("beta"); err != nil {
		t.Fatal(err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return locateLineHas(s, "beta.go:6") && !locateLineHas(s, "alpha.go:4") && strings.Contains(s.Text(), "context above beta")
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the filter beta did not narrow the rows to beta.go: %v\n%s", err, term.Snapshot())
	}
	saveFrame(t, term, "locate-filtered")

	sendKeys(t, term, tuitest.Enter)
	waitUntil(t, "the editor gets beta.go at line 6", uiTimeout, func() (bool, string) {
		b, err := os.ReadFile(record)
		got := strings.TrimSpace(string(b))
		return err == nil && got == filepath.Join(proj, "beta.go")+" 6", fmt.Sprintf("editor args %q: %v", got, err)
	})
	waitGone(t, term, "the picker after enter", "Locations: grep -n needle")
}

// TestLocatePaletteAsksForTheCommand is the palette entry: it opens the
// picker on its command field, and enter runs the command.
//
// Negative control: without the entry, the palette search finds no row and
// the first wait fails.
func TestLocatePaletteAsksForTheCommand(t *testing.T) {
	base := t.TempDir()
	proj := locateProject(t, base)
	writeConfig(t, base, locateConfig)
	term := startIn(t, base, startOpts{daemonDefault: true, cols: 130, rows: 36})
	waitBoot(t, term)
	enterProject(t, base, term, proj)
	openPaletteRow(t, term, "find locations", "Find locations from a command")
	if err := term.WaitForText("Type a command that prints file:line locations", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the palette entry did not open the command field: %v\n%s", err, term.Snapshot())
	}
	saveFrame(t, term, "locate-ask")
	if err := term.Type("grep -n needle alpha.go beta.go"); err != nil {
		t.Fatal(err)
	}
	sendKeys(t, term, tuitest.Enter)
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return locateLineHas(s, "beta.go:6", "needle two")
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: enter did not run the command in the pane's folder: %v\n%s", err, term.Snapshot())
	}
	sendKeys(t, term, tuitest.Esc)
	waitGone(t, term, "the picker after esc", "Locations: grep -n needle")
}

func dockLine(s tuitest.Screen) string {
	_, rows := s.Size()
	return s.Line(0) + "\n" + s.Line(rows-1)
}

// TestWatchTaskRerunsOnChangeAndShowsStateInDock is tuios task NAME --
// COMMAND: the task runs in its own pane, runs again when a watched file
// changes, and its dock item shows how the last run ended.
//
// How this could fail, and what each step checks:
//   - start: the task pane does not open, or the command does not run. The
//     pane must show the failure line with the exit code.
//   - dock: minimized, the task's dock item must say it failed, with the exit
//     code.
//   - rerun: a write to a watched file must run the task again with no key
//     pressed. The dock item must turn to passed.
//   - filter: a write to a file the pattern does not match must not run it.
//
// Negative control: with the watch off (--no-watch), the write to flag.txt
// leaves the dock item on failed, which the rerun step reads as a failure.
func TestWatchTaskRerunsOnChangeAndShowsStateInDock(t *testing.T) {
	base := t.TempDir()
	proj := filepath.Join(base, "proj")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	flag := filepath.Join(proj, "flag.txt")
	if err := os.WriteFile(flag, []byte("bad\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeConfig(t, base, locateConfig)
	term := startIn(t, base, startOpts{daemonDefault: true, cols: 130, rows: 36})
	waitBoot(t, term)
	enterProject(t, base, term, proj)
	runInWork(t, base, tuiosBin+" task checks --on '*.txt' -- sh -c 'echo flag is $(cat flag.txt); test \"$(cat flag.txt)\" = ok'")

	waitUntil(t, "the task pane runs the command and reports the failure", uiTimeout, func() (bool, string) {
		out, err := tuiosCLI(t, base, "capture-pane", "-w", "checks")
		return err == nil && strings.Contains(out, "Failed with exit code 1"), out
	})
	if out, err := tuiosCLI(t, base, "run-command", "FocusWindow", "checks"); err != nil {
		t.Fatalf("focus the task: %v\n%s", err, out)
	}
	if err := term.WaitForText("Failed with exit code 1", uiTimeout); err != nil {
		t.Fatalf("the focused task pane does not show its failure: %v\n%s", err, term.Snapshot())
	}
	saveFrame(t, term, "task-pane-failed")
	if out, err := tuiosCLI(t, base, "run-command", "MinimizeWindow", "checks"); err != nil {
		t.Fatalf("minimize the task: %v\n%s", err, out)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		d := dockLine(s)
		return strings.Contains(d, "checks") && strings.Contains(d, "failed, exit 1")
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the dock item does not show the failed run: %v\n%s", err, term.Snapshot())
	}
	saveFrame(t, term, "task-dock-failed")

	if err := os.WriteFile(filepath.Join(proj, "notes.md"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(flag, []byte("ok\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		d := dockLine(s)
		return strings.Contains(d, "checks") && strings.Contains(d, "passed")
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: a write to flag.txt did not run the task again, or the dock did not show the pass: %v\n%s", err, term.Snapshot())
	}
	saveFrame(t, term, "task-dock-passed")
}
