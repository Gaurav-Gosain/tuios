package tuie2e

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
	"tuios.dev/shot"
)

// The rail's files section, on the host's own grid.
//
// Everything else that covers the section renders the rail in process and reads
// the strings back. This drives it the way a person does: a real shell reports a
// real directory, a real click puts the section on the rail, and the names are
// read off the terminal the client drew into. Model state and pixels disagreeing
// is the failure this codebase keeps hitting, and a rail that lays out correctly
// in a unit test and lands in the wrong columns on screen would pass every other
// test the section has.

// fileViewFixture builds a directory whose listing has a knowable shape: two
// folders and one file, named so that folders-first and plain alphabetical
// disagree.
func fileViewFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, d := range []string{"zulu", "alpha"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "brief.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// TestRailFilesSectionListsThePanesFolder. After a click walks the listing
// into a subfolder, a "back to pane folder" row is on top of the listing. A
// click on it lists the pane's folder again, and the row goes.
//
// Negative control, confirmed red: skip the files section in the layout draw
// loop of sidebarPanelLinesForTree and the wait for the listing times out.
// Without the back row (origin/main), the wait for it times out.
func TestRailFilesSectionListsThePanesFolder(t *testing.T) {
	dir := fileViewFixture(t)

	term, _ := start(t, startOpts{})
	waitBoot(t, term)
	newWindow(t, term)
	waitWindowCount(t, term, 1, "opening a shell for the listing")

	// The pane says where it is, the way a shell with OSC 7 does. The harness
	// shell has no such integration of its own, so the escape is printed
	// outright: it is the same sequence and the same handler either way, and a
	// test that depended on which shell the machine has would be testing that.
	enterTerminalMode(t, term)
	// The marker is a short constant rather than the path. A temp directory is
	// long enough to wrap across two pane lines, and WaitForText looks for its
	// text on one: waiting for the path made the test's own name a thing that
	// could break it.
	runInShell(t, term, "cd "+dir+" && printf 'in-the-%s\\n' dir", "in-the-dir", uiTimeout)
	runInShell(t, term,
		`printf '\033]7;file://%s\033\\%s\n' "$PWD" mar""ked`, "marked", uiTimeout)
	// A clear screen, so the frames show no scratch path in the pane.
	runInShell(t, term, "clear; printf 'rea%s\\n' dy", "ready", uiTimeout)
	leaveTerminalMode(t, term)

	toggleSidebarViaPalette(t, term)
	if err := term.WaitForText(sidebarHeader, uiTimeout); err != nil {
		t.Fatalf("the rail never came up: %v\n%s", err, term.Snapshot())
	}

	// No gesture opens it. The section is part of the rail's shipped layout and
	// it follows the focused pane, so the listing arrives on its own once the
	// shell has said where it is. That is the change this branch made, and
	// waiting for it rather than clicking for it is what checks it.

	// The listing sits beside the rail's other sections rather than replacing
	// them, which is the design decision this branch changed: both halves are
	// checked, so a listing that took the rail over fails as loudly as one that
	// never appears.
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		txt := s.Text()
		return strings.Contains(txt, "alpha/") && strings.Contains(txt, sidebarHeader)
	}, uiTimeout); err != nil {
		t.Fatalf("the files section never listed the pane's folder: %v\n%s", err, term.Snapshot())
	}

	snap := term.Screen()
	txt := snap.Text()
	for _, want := range []string{"alpha/", "zulu/", "brief.txt", filepath.Base(dir)} {
		if !strings.Contains(txt, want) {
			t.Errorf("the listing does not show %q:\n%s", want, term.Snapshot())
		}
	}
	// A folder wears a trailing slash and a file does not, which is the whole
	// of `ls -F`'s distinction and is what the row says with no icon at all.
	if strings.Contains(txt, "brief.txt/") {
		t.Errorf("a file was drawn as a folder:\n%s", term.Snapshot())
	}
	// Folders first, so alpha and zulu are both above brief.txt.
	if _, zRow, ok := findOnGrid(snap, "zulu/"); ok {
		if _, bRow, ok := findOnGrid(snap, "brief.txt"); ok && zRow > bRow {
			t.Errorf("zulu/ is on row %d, below brief.txt on row %d", zRow, bRow)
		}
	}

	// Clicking a folder walks the listing into it, and nothing is typed at the
	// pane: the shell is still where it was.
	aCol, aRow, ok := findOnGrid(snap, "alpha/")
	if !ok {
		t.Fatalf("no row to click:\n%s", term.Snapshot())
	}
	mouseClick(t, term, aCol, aRow, tuitest.MouseLeft, 0)
	// alpha holds nothing, so the listing is the way back out and the word for
	// having nothing in it. Both are the proof that the click moved the view
	// rather than that it did nothing at all.
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		txt := s.Text()
		return strings.Contains(txt, "empty") && strings.Contains(txt, "/alpha")
	}, uiTimeout); err != nil {
		t.Fatalf("clicking a folder did not walk into it: %v\n%s", err, term.Snapshot())
	}
	if strings.Contains(term.Screen().Text(), "cd "+filepath.Join(dir, "alpha")) {
		t.Errorf("clicking a folder typed a cd at the pane:\n%s", term.Snapshot())
	}

	// The listing is not the pane's folder now, so the back row is on top.
	const backRow = "back to pane folder"
	if err := term.WaitForText(backRow, uiTimeout); err != nil {
		copiesFrame(t, term, "rail-files-back-missing")
		t.Fatalf("ASSERTION: a listing away from the pane's folder has no back row: %v\n%s", err, term.Snapshot())
	}
	copiesFrame(t, term, "rail-files-back-row")
	bCol, bRow, _ := findOnGrid(term.Screen(), backRow)
	mouseClick(t, term, bCol, bRow, tuitest.MouseLeft, 0)
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		txt := s.Text()
		return strings.Contains(txt, "brief.txt") && !strings.Contains(txt, backRow)
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the back row did not list the pane's folder again, or it stayed: %v\n%s", err, term.Snapshot())
	}
	copiesFrame(t, term, "rail-files-back-done")

	// The footer control is the switch, and it is the way off as well as on: a
	// section the user cannot take off the rail is one they are stuck with.
	col, row, ok := findFooterFiles(term.Screen())
	if !ok {
		t.Fatalf("the rail drew no files control:\n%s", term.Snapshot())
	}
	mouseClick(t, term, col+1, row, tuitest.MouseLeft, 0)
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		txt := s.Text()
		return !strings.Contains(txt, "brief.txt") && strings.Contains(txt, sidebarHeader)
	}, uiTimeout); err != nil {
		t.Fatalf("the footer control did not take the section off the rail: %v\n%s", err, term.Snapshot())
	}

	alive(t, term, "after browsing the rail's files section")
}

// findFooterFiles locates the footer's "files" control, which is the last row
// of the rail. The word also names the section's own header, so a plain search
// for it finds the header first and clicks a path instead of a control.
func findFooterFiles(s tuitest.Screen) (int, int, bool) {
	lines := strings.Split(s.Text(), "\n")
	for row, line := range slices.Backward(lines) {
		if col := strings.Index(line, "files"); col >= 0 {
			return col, row, true
		}
	}
	return 0, 0, false
}

// TestSidebarFileEditor checks the persisted settings field, folder navigation,
// binary refusal and the editor's argv on standalone and daemon panes.
func TestSidebarFileEditor(t *testing.T) {
	for _, daemon := range []bool{false, true} {
		t.Run(map[bool]string{false: "standalone", true: "daemon"}[daemon], func(t *testing.T) {
			dir := fileViewFixture(t)
			folder := filepath.Join(dir, "alpha")
			name := "note $(touch injected).txt"
			for name, data := range map[string][]byte{
				name: []byte("editable text\n"), "binary.bin": {0, 1, 2},
			} {
				if err := os.WriteFile(filepath.Join(folder, name), data, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			editor := filepath.Join(t.TempDir(), "test editor")
			if err := os.WriteFile(editor, []byte("#!/bin/sh\nprintf 'EDITOR_ARG:%s\\n' \"$1\"\nprintf 'EDITOR_FILE:%s\\n' \"$(basename \"$2\")\"\nsleep 60\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			term, base := start(t, startOpts{daemonDefault: daemon, cols: 160, rows: 40})
			waitBoot(t, term)
			newWindow(t, term)
			waitWindowCount(t, term, 1, "opening a shell")
			openSettings(t, term)
			if err := term.SendKeys("/", "file editor"); err != nil {
				t.Fatal(err)
			}
			if err := term.WaitForText("File editor", uiTimeout); err != nil {
				t.Fatalf("editor setting missing: %v\n%s", err, term.Snapshot())
			}
			if err := term.SendKeys(tuitest.Tab); err != nil {
				t.Fatal(err)
			}
			if err := term.WaitFor(func(s tuitest.Screen) bool {
				return selectedSettingsRow(s, "File editor") != "" && !strings.Contains(s.Text(), "matches")
			}, uiTimeout); err != nil {
				t.Fatalf("could not reach the Sidebar editor row: %v\n%s", err, term.Snapshot())
			}
			command := "'" + editor + "' --test"
			if err := term.SendKeys(tuitest.Enter, command, tuitest.Enter); err != nil {
				t.Fatal(err)
			}
			configPath := filepath.Join(xdgDir(base, "XDG_CONFIG_HOME"), "tuios", "config.toml")
			deadline := time.Now().Add(uiTimeout)
			for {
				data, err := os.ReadFile(configPath)
				if err == nil && strings.Contains(string(data), "test editor") {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("editor setting not persisted: %v\n%s", err, data)
				}
				time.Sleep(20 * time.Millisecond)
			}
			if err := term.SendKeys(tuitest.Ctrl('c')); err != nil {
				t.Fatal(err)
			}
			if err := term.WaitFor(func(s tuitest.Screen) bool {
				return !strings.Contains(s.Text(), "File editor")
			}, uiTimeout); err != nil {
				t.Fatalf("settings did not close: %v\n%s", err, term.Snapshot())
			}
			enterTerminalMode(t, term)
			runInShell(t, term, "cd "+dir+" && printf '\\033]7;file://%s\\033\\\\%s\\n' \"$PWD\" lis\"\"ted", "listed", uiTimeout)
			leaveTerminalMode(t, term)
			toggleSidebarViaPalette(t, term)
			waitForAll(t, term, uiTimeout, "folder listing", "alpha/", "brief.txt")
			if err := term.SendKeys("s"); err != nil {
				t.Fatal(err)
			}
			col, row, _ := findOnGrid(term.Screen(), "alpha/")
			mouseClick(t, term, col, row, tuitest.MouseLeft, 0)
			waitForAll(t, term, uiTimeout, "folder navigation", "binary.bin", "note $(touch")
			// ctrl+click puts the cursor on the row without quick look.
			col, row, _ = findOnGrid(term.Screen(), "binary.bin")
			mouseClick(t, term, col, row, tuitest.MouseLeft, tuitest.ModCtrl)
			clickNoteGone(t, term)
			if err := term.SendKeys(tuitest.Enter); err != nil {
				t.Fatal(err)
			}
			if err := term.WaitForText("Copied the path.", uiTimeout); err != nil {
				t.Fatalf("Enter changed its navigation action: %v\n%s", err, term.Snapshot())
			}
			// CSI-u carries Shift+Enter distinctly from plain Enter.
			if err := term.SendKeys("\x1b[13;2u"); err != nil {
				t.Fatal(err)
			}
			if err := term.WaitForText("It is not a text file.", uiTimeout); err != nil {
				t.Fatalf("binary file was not refused: %v\n%s", err, term.Snapshot())
			}
			waitWindowCount(t, term, 1, "refusing a binary file")
			col, row, _ = findOnGrid(term.Screen(), "note $(touch")
			mouseClick(t, term, col, row, tuitest.MouseLeft, tuitest.ModCtrl)
			if err := term.SendKeys("\x1b[13;2u"); err != nil {
				t.Fatal(err)
			}
			waitForAll(t, term, uiTimeout, "editor invocation", "EDITOR_ARG:--test", "EDITOR_FILE:"+name)
			waitWindowCount(t, term, 2, "opening the editor")
			if _, err := os.Stat(filepath.Join(folder, "injected")); !os.IsNotExist(err) {
				t.Fatalf("file name was executed through a shell: %v", err)
			}
			saveArtifact(t, term, artifactDir(t), "editor-open")
			alive(t, term, "after opening the configured editor")
		})
	}
}

// TestSidebarFileSearch opens the Files view with Ctrl+B f and searches with
// ctrl+f in it. A result takes the view into its folder with the cursor on
// it, ctrl+f searches again from the view, and e edits the result.
func TestSidebarFileSearch(t *testing.T) {
	for _, daemon := range []bool{false, true} {
		t.Run(map[bool]string{false: "standalone", true: "daemon"}[daemon], func(t *testing.T) {
			dir := fileViewFixture(t)
			if err := os.WriteFile(filepath.Join(dir, "alpha", "needle.txt"), []byte("found\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			editor := filepath.Join(t.TempDir(), "editor")
			if err := os.WriteFile(editor, []byte("#!/bin/sh\nprintf 'FOUND_FILE:%s\\n' \"$(basename \"$1\")\"\nsleep 60\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			term, _ := start(t, startOpts{daemonDefault: daemon, env: []string{"EDITOR=" + editor}})
			waitBoot(t, term)
			newWindow(t, term)
			waitWindowCount(t, term, 1, "opening a shell")
			enterTerminalMode(t, term)
			runInShell(t, term, "cd "+dir+" && printf '\\033]7;file://%s\\033\\\\%s\\n' \"$PWD\" lis\"\"ted", "listed", uiTimeout)
			if err := term.SendKeys(tuitest.Ctrl('b'), "f"); err != nil {
				t.Fatal(err)
			}
			if err := term.WaitFor(func(s tuitest.Screen) bool {
				return strings.Contains(s.Text(), "this machine") && !strings.Contains(s.Text(), "Search files")
			}, uiTimeout); err != nil {
				t.Fatalf("Ctrl+B f did not open the Files view on its list: %v\n%s", err, term.Snapshot())
			}
			if err := term.SendKeys(tuitest.Ctrl('f')); err != nil {
				t.Fatal(err)
			}
			if err := term.WaitForText("Search files", uiTimeout); err != nil {
				t.Fatalf("file search did not open: %v\n%s", err, term.Snapshot())
			}
			if err := term.SendKeys("needle.txt"); err != nil {
				t.Fatal(err)
			}
			if err := term.WaitForText("alpha/needle.txt", uiTimeout); err != nil {
				t.Fatalf("nested file was not found: %v\n%s", err, term.Snapshot())
			}
			if err := term.SendKeys(tuitest.Enter); err != nil {
				t.Fatal(err)
			}
			if err := term.WaitFor(func(s tuitest.Screen) bool {
				return strings.Contains(s.Text(), "this machine") && strings.Contains(s.Text(), "needle.txt") && strings.Contains(s.Text(), "alpha") && !strings.Contains(s.Text(), "Search files")
			}, uiTimeout); err != nil {
				t.Fatalf("selection did not navigate the Files view: %v\n%s", err, term.Snapshot())
			}
			if err := term.SendKeys(tuitest.Ctrl('f')); err != nil {
				t.Fatal(err)
			}
			if err := term.WaitForText("Search files", uiTimeout); err != nil {
				t.Fatalf("the view's find key did not open search: %v\n%s", err, term.Snapshot())
			}
			if err := term.SendKeys(tuitest.Esc); err != nil {
				t.Fatal(err)
			}
			if err := term.WaitFor(func(s tuitest.Screen) bool {
				return !strings.Contains(s.Text(), "Search files")
			}, uiTimeout); err != nil {
				t.Fatalf("file search did not close: %v\n%s", err, term.Snapshot())
			}
			// e edits the row under the view's cursor: the result.
			if err := term.SendKeys("e"); err != nil {
				t.Fatal(err)
			}
			if err := term.WaitForText("FOUND_FILE:needle.txt", uiTimeout); err != nil {
				t.Fatalf("selected result was not editable: %v\n%s", err, term.Snapshot())
			}
			saveArtifact(t, term, artifactDir(t), "file-search-result")
		})
	}
}

// TestRailFilesSectionFollowsTheDisk is issue #313: a file deleted from the
// pane, or added or deleted by another program, stayed on the rail until the
// listing was asked for again by moving away and back.
//
// Every name the test changes is spelled so that the pane never prints it
// whole. The pane shares the screen with the rail, so a name echoed by the
// shell would satisfy a wait that is meant to read the rail.
//
// Negative control, confirmed red: remove the call to syncFileWatch in
// HandleFileList and both subtests time out waiting for gone.txt to leave the
// rail.
func TestRailFilesSectionFollowsTheDisk(t *testing.T) {
	for _, daemon := range []bool{false, true} {
		t.Run(map[bool]string{false: "standalone", true: "daemon"}[daemon], func(t *testing.T) {
			dir := fileViewFixture(t)
			for _, name := range []string{"gone.txt", "kept.txt"} {
				if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			term, _ := start(t, startOpts{daemonDefault: daemon})
			waitBoot(t, term)
			newWindow(t, term)
			waitWindowCount(t, term, 1, "opening a shell for the listing")
			enterTerminalMode(t, term)
			runInShell(t, term, "cd "+dir+" && printf '\\033]7;file://%s\\033\\\\%s\\n' \"$PWD\" lis\"\"ted", "listed", uiTimeout)
			leaveTerminalMode(t, term)
			toggleSidebarViaPalette(t, term)

			// The positive half: the rail lists the folder, so every wait below
			// reads a listing that exists.
			waitForAll(t, term, uiTimeout, "the first listing", "gone.txt", "kept.txt", "brief.txt")
			dirArt := artifactDir(t)
			saveArtifact(t, term, dirArt, "before")

			// Deleted from the pane, the way the issue reports it.
			enterTerminalMode(t, term)
			runInShell(t, term, "rm g\"\"one.txt && printf 'remo%s\\n' ved", "removed", uiTimeout)
			if err := term.WaitFor(func(s tuitest.Screen) bool {
				txt := s.Text()
				return !strings.Contains(txt, "gone.txt") && strings.Contains(txt, "kept.txt")
			}, uiTimeout); err != nil {
				saveArtifact(t, term, dirArt, "stale-after-pane-delete")
				t.Fatalf("gone.txt stayed on the rail after the pane deleted it: %v\n%s", err, term.Snapshot())
			}
			saveArtifact(t, term, dirArt, "after-pane-delete")

			// Changed by another program, with nothing typed at the pane.
			if err := os.WriteFile(filepath.Join(dir, "outside.txt"), nil, 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(filepath.Join(dir, "brief.txt")); err != nil {
				t.Fatal(err)
			}
			if err := term.WaitFor(func(s tuitest.Screen) bool {
				txt := s.Text()
				return strings.Contains(txt, "outside.txt") && !strings.Contains(txt, "brief.txt") &&
					strings.Contains(txt, "kept.txt")
			}, uiTimeout); err != nil {
				saveArtifact(t, term, dirArt, "stale-after-outside-change")
				t.Fatalf("the rail did not follow a change made outside tuios: %v\n%s", err, term.Snapshot())
			}
			saveArtifact(t, term, dirArt, "after-outside-change")
			alive(t, term, "after the folder changed under the rail")
		})
	}
}

// longListingFixture is fileViewFixture with forty files after the folders and
// one more after those, so the listing is longer than the files section, and
// a folder tree inside alpha for the tree style: alpha holds inner/ and
// a1.txt, inner holds l2/ and deep.txt, and l2/l3/l4 holds leaf.txt, five
// levels down.
func longListingFixture(t *testing.T) string {
	t.Helper()
	dir := fileViewFixture(t)
	if err := os.MkdirAll(filepath.Join(dir, "alpha", "inner", "l2", "l3", "l4"), 0o755); err != nil {
		t.Fatal(err)
	}
	files := []string{"alpha/a1.txt", "alpha/inner/deep.txt", "alpha/inner/l2/l3/l4/leaf.txt", "zz-last.txt"}
	for i := range 40 {
		files = append(files, fmt.Sprintf("f-%02d.txt", i))
	}
	for _, name := range files {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(name)), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// cursorToFirstName walks the rail's cursor down until Y copies a path, which
// is the first name of the files listing: alpha. Y does nothing off a name.
func cursorToFirstName(t *testing.T, term *tuitest.Terminal, out *lockedBuffer, dir string) {
	t.Helper()
	from := len(clipboardWrites(out))
	for range 40 {
		sendKeys(t, term, "j", "Y")
		time.Sleep(100 * time.Millisecond)
		if len(clipboardWrites(out)) > from {
			waitClipboardSequence(t, term, out, from, filepath.Join(dir, "alpha"))
			return
		}
	}
	t.Fatalf("Y on the rows of the listing wrote nothing to the clipboard\n%s", term.Snapshot())
}

// copiedRowIs presses Y and checks that the cursor's row is want, by the path
// Y copies, and that the row is drawn, by its name on the screen.
func copiedRowIs(t *testing.T, term *tuitest.Terminal, out *lockedBuffer, want string) {
	t.Helper()
	from := len(clipboardWrites(out))
	sendKeys(t, term, "Y")
	waitClipboardSequence(t, term, out, from, want)
	if err := term.WaitForText(filepath.Base(want), uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the cursor is on %s, and the rail does not draw it: %v\n%s",
			filepath.Base(want), err, term.Snapshot())
	}
}

// TestRailFilesSectionScrollsWithTheCursor is issue #1102: j and G moved the
// keyboard cursor past the last name the files section drew, and the section
// did not scroll, so the cursor went off the screen. It runs on both styles,
// and the tree subtest then opens and closes folders the way neo-tree does:
// l opens, h closes or goes up to the folder, a click toggles, and a file made
// inside an open folder shows without a key.
//
// How this could pass wrongly, written down first:
//   - The name could be on screen in the pane, not the rail. No name the test
//     waits for is ever printed in the pane.
//   - The cursor could be on another row while the name happens to be drawn.
//     Y copies the cursor row's path, and the copy must be that name's path.
//   - Fast keys could be dropped while a frame is pending. The walk sends all
//     its keys at once.
//   - A tree row could copy the wrong folder's path. deep.txt's path has two
//     folders in it, and h must land on alpha by its own path.
//
// NEGATIVE CONTROL: with sidebarFilesCursorMove and sidebarFilesCursorJump
// cut to return false, both subtests fail: G leaves the cursor off the
// listing and Y copies no zz-last.txt.
func TestRailFilesSectionScrollsWithTheCursor(t *testing.T) {
	for _, style := range []string{"list", "tree"} {
		t.Run(style, func(t *testing.T) {
			dir := longListingFixture(t)
			out := &lockedBuffer{}
			term, base := start(t, startOpts{daemonDefault: style == "tree", out: out})
			waitBoot(t, term)
			newWindow(t, term)
			waitWindowCount(t, term, 1, "opening a shell for the listing")
			if style == "tree" {
				for key, val := range map[string]string{"files_style": "tree", "folder_click": "both"} {
					if o, err := tuiosCLI(t, base, "set-config", "appearance.sidebar."+key, val); err != nil {
						t.Fatalf("set %s: %v\n%s", key, err, o)
					}
				}
			}
			enterTerminalMode(t, term)
			runInShell(t, term, "cd "+dir+" && printf '\\033]7;file://%s\\033\\\\%s\\n' \"$PWD\" lis\"\"ted", "listed", uiTimeout)
			leaveTerminalMode(t, term)
			toggleSidebarViaPalette(t, term)
			waitForAll(t, term, uiTimeout, "the listing", "alpha/", "zulu/")
			sendKeys(t, term, "s")
			cursorToFirstName(t, term, out, dir)
			copiesFrame(t, term, "rail-files-"+style+"-top")

			// G: the last name of the listing, which the section does not draw
			// until it scrolls.
			sendKeys(t, term, "G")
			copiedRowIs(t, term, out, filepath.Join(dir, "zz-last.txt"))
			copiesFrame(t, term, "rail-files-"+style+"-end")

			// g goes to the first row, "..", and a walk of j sends every key
			// at once, past the fold.
			sendKeys(t, term, "g", "j")
			copiedRowIs(t, term, out, filepath.Join(dir, "alpha"))
			// alpha, zulu, brief.txt, then the forty files.
			for range 42 {
				sendKeys(t, term, "j")
			}
			copiedRowIs(t, term, out, filepath.Join(dir, "f-39.txt"))
			copiesFrame(t, term, "rail-files-"+style+"-walk")
			if style == "list" {
				alive(t, term, "after scrolling the files list")
				return
			}

			// The tree. l on alpha opens it in place, under its row.
			sendKeys(t, term, "g", "j")
			copiedRowIs(t, term, out, filepath.Join(dir, "alpha"))
			sendKeys(t, term, "l")
			waitForAll(t, term, uiTimeout, "alpha open", "inner/", "a1.txt")
			// l on an open folder goes to its first name, and l opens that.
			sendKeys(t, term, "l", "l")
			waitForAll(t, term, uiTimeout, "inner open", "deep.txt")
			snap := term.Screen().Text()
			if !strings.Contains(snap, "│ └") || !strings.Contains(snap, "\uf47c") || !strings.Contains(snap, "\uf460") {
				t.Errorf("ASSERTION: the open folders draw no indent guides or open mark:\n%s", term.Snapshot())
			}
			// Five levels down: l goes into each folder and opens it.
			for _, next := range []string{"l3/", "l4/", "leaf.txt"} {
				sendKeys(t, term, "l", "l")
				waitForAll(t, term, uiTimeout, "the next level", next)
			}
			sendKeys(t, term, "l")
			copiedRowIs(t, term, out, filepath.Join(dir, "alpha", "inner", "l2", "l3", "l4", "leaf.txt"))
			copiesFrame(t, term, "rail-files-tree-deep")
			// Back up and shut them: h on a name goes to its folder, h on an
			// open folder closes it.
			sendKeys(t, term, "h", "h", "h", "h", "h", "h")
			if err := term.WaitFor(func(s tuitest.Screen) bool {
				return !strings.Contains(s.Text(), "l3/")
			}, uiTimeout); err != nil {
				t.Fatalf("ASSERTION: h did not close l2: %v\n%s", err, term.Snapshot())
			}
			copiedRowIs(t, term, out, filepath.Join(dir, "alpha", "inner", "l2"))
			sendKeys(t, term, "j")
			copiedRowIs(t, term, out, filepath.Join(dir, "alpha", "inner", "deep.txt"))
			copiesFrame(t, term, "rail-files-tree-open")

			// A file made in an open folder shows with no key pressed.
			if err := os.WriteFile(filepath.Join(dir, "alpha", "inner", "made-outside.txt"), nil, 0o644); err != nil {
				t.Fatal(err)
			}
			waitForAll(t, term, uiTimeout, "the change in an open folder", "made-outside.txt")

			// inner deleted and made again under the same path, faster than the
			// rail reads alpha: it stays open, its old watch is gone with the
			// old folder, and a file made in the new one must still show.
			inner := filepath.Join(dir, "alpha", "inner")
			if err := os.RemoveAll(inner); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(inner, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := term.WaitFor(func(s tuitest.Screen) bool {
				return !strings.Contains(s.Text(), "deep.txt")
			}, uiTimeout); err != nil {
				t.Fatalf("ASSERTION: the rail kept the names of the deleted inner: %v\n%s", err, term.Snapshot())
			}
			time.Sleep(1500 * time.Millisecond)
			if err := os.WriteFile(filepath.Join(inner, "after-replace.txt"), nil, 0o644); err != nil {
				t.Fatal(err)
			}
			if err := term.WaitForText("after-replace.txt", uiTimeout); err != nil {
				t.Fatalf("ASSERTION: a file made in the new inner never showed: %v\n%s", err, term.Snapshot())
			}
			// The cursor was on deep.txt, which is gone. It is on the nearest
			// row above it now, inner, and not on the rail's first row.
			copiedRowIs(t, term, out, inner)
			copiesFrame(t, term, "rail-files-tree-replaced")

			// h on an open folder closes it, and h on a closed one goes up to
			// its folder.
			sendKeys(t, term, "h")
			if err := term.WaitFor(func(s tuitest.Screen) bool {
				return !strings.Contains(s.Text(), "after-replace.txt") && strings.Contains(s.Text(), "inner/")
			}, uiTimeout); err != nil {
				t.Fatalf("ASSERTION: h did not close inner: %v\n%s", err, term.Snapshot())
			}
			sendKeys(t, term, "h")
			copiedRowIs(t, term, out, filepath.Join(dir, "alpha"))

			// A click on a folder closes it, and a second one opens it again,
			// with inner still closed. folder_click is "both": a tree folder
			// only opens, and the root stays where it is.
			col, row, ok := findOnGrid(term.Screen(), "alpha/")
			if !ok {
				t.Fatalf("no alpha row:\n%s", term.Snapshot())
			}
			mouseClick(t, term, col, row, tuitest.MouseLeft, 0)
			if err := term.WaitFor(func(s tuitest.Screen) bool {
				return !strings.Contains(s.Text(), "inner/")
			}, uiTimeout); err != nil {
				t.Fatalf("ASSERTION: a click did not close alpha: %v\n%s", err, term.Snapshot())
			}
			mouseClick(t, term, col, row, tuitest.MouseLeft, 0)
			waitForAll(t, term, uiTimeout, "alpha open again", "inner/", "a1.txt")
			if txt := term.Screen().Text(); strings.Contains(txt, "after-replace.txt") || strings.Contains(txt, "/alpha") {
				t.Errorf("ASSERTION: inner opened with alpha, or the click typed a cd:\n%s", term.Snapshot())
			}
			copiesFrame(t, term, "rail-files-tree-click")
			alive(t, term, "after browsing the files tree")
		})
	}
}

// TestPathPickerTypesAPath opens the path picker at a shell prompt, filters
// the pane's folder, walks into a folder with Tab, and types the chosen file's
// path into the shell line with Enter. The shell then runs the line, so the
// path is proved by the shell reading the file, not by the text on screen.
//
// How this could pass wrongly, written down first:
//   - The names could be on screen in the pane, not the picker. The pane
//     never prints a name the test waits for: the cd is echoed by its path,
//     and the file's content is the marker.
//   - Enter could type a path the shell cannot read: a name with a space must
//     arrive quoted. The file's name has a space, and cat must print it.
//   - The filter could do nothing and Tab walk into the first folder anyway.
//     The first folder is alpha, so the filter picks zulu, the second one.
//   - The picker could type into the pane while it is open. The line is
//     checked to hold only "cat " until Enter.
//
// NEGATIVE CONTROL: with PathPickerAccept returning before w.Paste, the wait
// for the typed path times out (run on the standalone subtest).
func TestPathPickerTypesAPath(t *testing.T) {
	for _, daemon := range []bool{false, true} {
		t.Run(map[bool]string{false: "standalone", true: "daemon"}[daemon], func(t *testing.T) {
			dir := fileViewFixture(t)
			if err := os.WriteFile(filepath.Join(dir, "zulu", "release notes.md"), []byte("PICKED-"+"FILE-OK\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "zulu", "build.log"), nil, 0o644); err != nil {
				t.Fatal(err)
			}
			term, _ := start(t, startOpts{daemonDefault: daemon})
			waitBoot(t, term)
			newWindow(t, term)
			waitWindowCount(t, term, 1, "opening a shell")
			enterTerminalMode(t, term)
			runInShell(t, term, "cd "+dir+" && clear && printf 'in-the-%s\\n' dir", "in-the-dir", uiTimeout)

			sendKeys(t, term, "cat ", tuitest.Alt(";"))
			if err := term.WaitFor(func(s tuitest.Screen) bool {
				txt := s.Text()
				return strings.Contains(txt, "brief.txt") && strings.Contains(txt, "zulu/")
			}, uiTimeout); err != nil {
				t.Fatalf("alt+; did not open the picker on the pane's folder: %v\n%s", err, term.Snapshot())
			}

			sendKeys(t, term, "zu")
			if err := term.WaitFor(func(s tuitest.Screen) bool {
				txt := s.Text()
				return !strings.Contains(txt, "brief.txt") && strings.Contains(txt, "zulu/")
			}, uiTimeout); err != nil {
				t.Fatalf("the filter did not narrow the list: %v\n%s", err, term.Snapshot())
			}

			sendKeys(t, term, tuitest.Tab)
			if err := term.WaitFor(func(s tuitest.Screen) bool {
				txt := s.Text()
				return strings.Contains(txt, "release notes.md") && strings.Contains(txt, "build.log")
			}, uiTimeout); err != nil {
				t.Fatalf("Tab did not walk into zulu: %v\n%s", err, term.Snapshot())
			}
			if strings.Contains(term.Screen().Text(), "cat z") {
				t.Fatalf("the picker typed into the pane while it was open:\n%s", term.Snapshot())
			}
			sendKeys(t, term, "rel")
			if err := term.WaitForText("zulu/rel", uiTimeout); err != nil {
				t.Fatalf("the filter line does not show the path walked: %v\n%s", err, term.Snapshot())
			}
			savePNG(t, term.Screen(), shot.XTermPalette(), artifactDir(t), "path-picker")
			saveArtifact(t, term, artifactDir(t), "path-picker")

			sendKeys(t, term, tuitest.Enter)
			if err := term.WaitForText("cat 'zulu/release notes.md'", uiTimeout); err != nil {
				t.Fatalf("Enter did not type the quoted path at the prompt: %v\n%s", err, term.Snapshot())
			}
			sendKeys(t, term, tuitest.Enter)
			if err := term.WaitForText("PICKED-FILE-OK", uiTimeout); err != nil {
				t.Fatalf("the shell could not read the typed path: %v\n%s", err, term.Snapshot())
			}
			if daemon {
				pathPickerStaysInANarrowPane(t, term, dir)
			}
			alive(t, term, "after typing a path with the picker")
		})
	}
}

// pathPickerStaysInANarrowPane splits the pane, puts the rail beside it, and
// opens the picker with the cursor near the new pane's right edge. The box
// must stay inside the pane: fitted only to the screen, it ran over the next
// pane and the rail.
//
// NEGATIVE CONTROL: with placePathPicker fitting the box to the screen (the
// room from pathPickerRoom ignored), the box's right edge lands on or past
// the pane's right border and the assertion fails.
func pathPickerStaysInANarrowPane(t *testing.T, term *tuitest.Terminal, dir string) {
	t.Helper()
	sendKeys(t, term, tuitest.Ctrl('b'), "|")
	waitWindowCount(t, term, 2, "splitting the pane")
	toggleSidebarViaPalette(t, term)
	if err := term.WaitForText(sidebarHeader, uiTimeout); err != nil {
		t.Fatalf("the rail never came up: %v\n%s", err, term.Snapshot())
	}
	runInShell(t, term, "cd "+dir+" && clear && echo nar\"\"row", "narrow", uiTimeout)

	// The pane's content starts where the shell printed narrow, and its
	// right border is the first border cell after it on that row.
	scr := term.Screen()
	left, row, ok := findOnGrid(scr, "narrow")
	if !ok {
		t.Fatalf("no output line to measure the pane by:\n%s", term.Snapshot())
	}
	right := gridCellAfter(scr, row, left, "│")
	if right < 0 {
		t.Fatalf("the pane has no right border on row %d:\n%s", row, term.Snapshot())
	}
	// The prompt is two cells, so this puts the cursor four cells from the
	// border, where a box anchored at the cursor would run past it.
	sendKeys(t, term, strings.Repeat("x", max(right-left-6, 1)), tuitest.Alt(";"))
	// The box's top border is the only "╭─ " on the screen: a pane's border
	// starts with its buttons, and the rail lists the same names as the box.
	if err := term.WaitForText("╭─ ", uiTimeout); err != nil {
		t.Fatalf("alt+; did not open the picker in the narrow pane: %v\n%s", err, term.Snapshot())
	}
	time.Sleep(200 * time.Millisecond)
	scr = term.Screen()
	boxLeft, boxTop := pathPickerCorner(scr)
	boxRight := gridCellAfter(scr, boxTop, boxLeft, "╮")
	savePNG(t, scr, shot.XTermPalette(), artifactDir(t), "path-picker-narrow-pane")
	saveArtifact(t, term, artifactDir(t), "path-picker-narrow-pane")
	if boxLeft < left || boxRight < 0 || boxRight >= right {
		t.Fatalf("the picker box spans columns %d to %d, outside the pane's content %d to %d:\n%s",
			boxLeft, boxRight, left, right-1, term.Snapshot())
	}
	sendKeys(t, term, tuitest.Esc)
	if err := term.WaitFor(func(s tuitest.Screen) bool { return !strings.Contains(s.Text(), "╭─ ") }, uiTimeout); err != nil {
		t.Fatalf("esc did not close the picker: %v\n%s", err, term.Snapshot())
	}
}

// pathPickerCorner is the cell of the picker box's top-left corner: a "╭"
// followed by "─" and a space, or (-1, -1).
func pathPickerCorner(s tuitest.Screen) (int, int) {
	cols, rows := s.Size()
	for r := range rows {
		for c := range cols - 2 {
			if s.Cell(c, r).Content == "╭" && s.Cell(c+1, r).Content == "─" && s.Cell(c+2, r).Content == " " {
				return c, r
			}
		}
	}
	return -1, -1
}

// gridCellAfter is the first column right of col on row whose cell is want,
// or -1.
func gridCellAfter(s tuitest.Screen, row, col int, want string) int {
	cols, _ := s.Size()
	for c := col + 1; c < cols; c++ {
		if s.Cell(c, row).Content == want {
			return c
		}
	}
	return -1
}

// gridCellBefore is the last column left of col on row whose cell is want,
// or -1.
func gridCellBefore(s tuitest.Screen, row, col int, want string) int {
	for c := col - 1; c >= 0; c-- {
		if s.Cell(c, row).Content == want {
			return c
		}
	}
	return -1
}

// dropShell is a shell the drag test runs in the pane, and the text a drop of
// each fixture name must put on its command line.
type dropShell struct {
	// name is the program, as the label names it and as PATH finds it.
	name string
	// start runs the shell with no user config, and ready is a command whose
	// output says it is reading input. Both are empty for the pane's own sh.
	start, ready, readyMark string
	// printf is the command the drops are appended to. It prints each
	// argument on a line of its own, in brackets.
	printf string
	// quote is the quoted form of a path, as written out by hand for this
	// shell. It is not the code under test.
	quote func(path string) string
}

func posixQuote(p string) string { return "'" + strings.ReplaceAll(p, "'", `'\''`) + "'" }

// runsAs is the program a pane runs when it starts shell: on macOS /bin/sh
// is a shim that runs bash, so a pane started as sh runs bash, and the rail
// names bash. The name is the kernel's accounting name of the shell, which
// the rail reads too (ucomm; on macOS comm is argv[0], sh); the second command
// keeps sh from running ps in its own place.
func runsAs(t *testing.T, shell string) string {
	t.Helper()
	if shell != "sh" {
		return shell
	}
	out, err := exec.Command("sh", "-c", "ps -o ucomm= -p $$; :").Output()
	if err != nil {
		t.Fatalf("ask sh what it runs as: %v", err)
	}
	return strings.TrimPrefix(filepath.Base(strings.TrimSpace(string(out))), "-")
}

// shPrompt matches a pane row that holds only sh's prompt, "$ ", as the
// harness sets PS1.
var shPrompt = regexp.MustCompile(`│\$ *│`)

// shPromptBack reports whether sh's prompt is on a row of the pane.
func shPromptBack(s tuitest.Screen) bool {
	_, rows := s.Size()
	for r := range rows {
		if shPrompt.MatchString(s.Line(r)) {
			return true
		}
	}
	return false
}

func dropShells() []dropShell {
	return []dropShell{
		{name: "sh", printf: `printf '[%s]\n' `, quote: posixQuote},
		{name: "bash", start: "PS1='B$ ' bash --norc --noprofile", ready: `echo READY""bash`, readyMark: "READYbash",
			printf: `printf '[%s]\n' `, quote: posixQuote},
		{name: "zsh", start: "PS1='Z$ ' zsh -f", ready: `echo READY""zsh`, readyMark: "READYzsh",
			printf: `printf '[%s]\n' `, quote: posixQuote},
		// fish reads \' and \\ inside single quotes as escapes, so the POSIX
		// form of a name with a backslash would lose it.
		{name: "fish", start: "fish --no-config", ready: `echo READY""fish`, readyMark: "READYfish",
			printf: `printf '[%s]\n' `, quote: func(p string) string {
				return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(p) + "'"
			}},
		// nu's single quotes are raw. A name with a quote goes in double
		// quotes, where \ and " are escaped. ^printf is the external printf.
		{name: "nu", start: "nu --no-config-file", ready: `echo ("READY" + "nu")`, readyMark: "READYnu",
			printf: `^printf '[%s]\n' `, quote: func(p string) string {
				if !strings.Contains(p, "'") {
					return "'" + p + "'"
				}
				return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(p) + `"`
			}},
	}
}

// TestRailFileDragIntoPane drags rows of the files section onto a shell pane
// and checks the exact text each drop puts on the command line, in every
// shell this machine has, then runs the line and checks the shell read back
// each name as it is on disk.
//
// How this could pass wrongly, written down first:
//   - The drop could paste the name bare. "$(touch pwned)" would then run, so
//     the test checks no file named pwned exists after each shell.
//   - The quoting could be POSIX in every shell. fish keeps a backslash only
//     when it is doubled, so back\slash.txt reads back wrong there, and nu has
//     no escape for a quote inside single quotes.
//   - The command line could match the echo of something else. The text is
//     the whole line from the printf to the last drop, and the output is the
//     shell's own, in brackets, one name per line.
//   - The label could name the wrong program. Each drag waits for the label
//     to name the shell in the pane before it is released.
//   - A press on a row could stop being a click. The I subtest clicks the row
//     first, which moves the cursor, and the drop path is not used for it.
//   - A refused pane could still get the text. The fake ssh echoes what the
//     terminal sends it, so a paste there would show on screen.
//
// NEGATIVE CONTROL: with quoteDropPath answering pastePathText for every
// dialect, the fish round fails on the first drop, it's a file.txt, whose
// POSIX form is not the fish form. See NEGATIVE_CONTROLS.md.
func TestRailFileDragIntoPane(t *testing.T) {
	// A short folder, so a command line with four paths fits on one row. It
	// is made under /tmp, not $TMPDIR: on macOS TMPDIR is a long folder under
	// /private/var/folders, and the line wraps.
	dir, err := os.MkdirTemp("/tmp", "dnd")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		t.Fatal(err)
	}
	names := []string{"it's a file.txt", "$(touch pwned)", `back\slash.txt`}
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(dir, n), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "a b"), 0o755); err != nil {
		t.Fatal(err)
	}
	// The rows dragged, in order, and the path each one pastes. A folder's
	// path ends in a slash.
	rows := append(slices.Clone(names), "a b/")
	paths := make([]string, len(rows))
	for i, r := range rows {
		paths[i] = filepath.Join(dir, r)
		if strings.HasSuffix(r, "/") {
			paths[i] += "/"
		}
	}
	// A stand-in for ssh: a program called ssh that holds the terminal. It is
	// this test binary, copied as ssh, reading its input as ssh does. A
	// script does not do: on macOS /bin/sh runs bash, and the process is
	// named bash. A copy of cat does not do either: a multi-call coreutils,
	// as Ubuntu 26.04 ships, refuses to run under another name.
	fakeBin := filepath.Dir(standInAs(t, "ssh"))

	const cols, rowsN = 260, 44
	term, _ := start(t, startOpts{daemonDefault: true, cols: cols, rows: rowsN})
	waitBoot(t, term)
	newWindow(t, term)
	waitWindowCount(t, term, 1, "opening a shell for the listing")
	enterTerminalMode(t, term)
	// clearPane clears the screen in the shell. Each call waits for a
	// marker of its own. A marker an earlier clear left on screen ends the
	// wait at once, and the keys typed next reach the shell while clear
	// still runs. When sh is dash, as on Debian and Ubuntu, there is no line
	// editor: the terminal echoes those keys, clear erases them from the
	// screen, and the command line on screen never matches.
	clears := 0
	clearPane := func(t *testing.T) {
		t.Helper()
		clears++
		m := fmt.Sprintf("CLEARED%d", clears)
		runInShell(t, term, "clear; echo "+splitMarker(m), m, uiTimeout)
	}
	runInShell(t, term, "cd "+dir+" && printf '\\033]7;file://%s\\033\\\\%s\\n' \"$PWD\" lis\"\"ted", "listed", uiTimeout)
	clearPane(t)
	leaveTerminalMode(t, term)
	toggleSidebarViaPalette(t, term)
	waitForAll(t, term, uiTimeout, "the listing", rows...)
	art := artifactDir(t)
	frame := func(name string) {
		t.Helper()
		saveArtifact(t, term, art, name)
		savePNG(t, term.Screen(), shot.XTermPalette(), art, name)
	}

	// Where each row is on the rail, read once while the pane shows none of
	// the names, and a cell well inside the pane.
	at := map[string][2]int{}
	for _, r := range rows {
		c, rr, ok := findOnGrid(term.Screen(), r)
		if !ok {
			t.Fatalf("no row for %q:\n%s", r, term.Snapshot())
		}
		at[r] = [2]int{c, rr}
	}
	railCol := at[rows[0]][0]
	paneCol := cols * 3 / 4
	if railCol > cols/2 {
		paneCol = cols / 4
	}
	paneRow := rowsN / 2

	// drag carries one row onto the pane, waits for the label to name the
	// program in it, and releases. shot names a frame taken mid-drag.
	drag := func(row, program, shot string) {
		t.Helper()
		from := at[row]
		mousePress(t, term, from[0], from[1], tuitest.MouseLeft, 0)
		steps := 6
		for i := 1; i <= steps; i++ {
			mouseMotion(t, term, from[0]+(paneCol-from[0])*i/steps, from[1]+(paneRow-from[1])*i/steps, tuitest.MouseLeft, 0)
		}
		want := "(" + program + ")"
		if err := term.WaitFor(func(s tuitest.Screen) bool {
			txt := s.Text()
			return strings.Contains(txt, row) && strings.Contains(txt, want)
		}, uiTimeout); err != nil {
			mouseRelease(t, term, paneCol, paneRow, tuitest.MouseLeft, 0)
			t.Fatalf("the label never named %s for %q: %v\n%s", want, row, err, term.Snapshot())
		}
		if shot != "" {
			frame(shot)
			checkDragLooks(t, term, at, row)
		}
		mouseRelease(t, term, paneCol, paneRow, tuitest.MouseLeft, 0)
		// The row is put down with the drop.
		if err := term.WaitFor(func(s tuitest.Screen) bool { return !dragRingUp(s) }, uiTimeout); err != nil {
			t.Fatalf("the target frame stayed up after the drop:\n%s", term.Snapshot())
		}
	}

	// On CI a missing fish or zsh fails the test instead of skipping its round.
	requireOnCI(t, "fish", "zsh")
	for i, sh := range dropShells() {
		if sh.start != "" {
			if _, err := exec.LookPath(sh.name); err != nil {
				t.Logf("%s is not installed; its round is skipped", sh.name)
				continue
			}
		}
		ok := t.Run(sh.name, func(t *testing.T) {
			enterTerminalMode(t, term)
			if sh.start != "" {
				if err := term.SendKeys(sh.start, tuitest.Enter); err != nil {
					t.Fatal(err)
				}
				runInShell(t, term, sh.ready, sh.readyMark, 3*uiTimeout)
			}
			if sh.start == "" {
				// sh may have no line editor, and then ctrl+l is a character.
				clearPane(t)
			} else {
				if err := term.SendKeys(tuitest.Ctrl('l')); err != nil {
					t.Fatal(err)
				}
				time.Sleep(300 * time.Millisecond)
			}
			if err := term.SendKeys(sh.printf); err != nil {
				t.Fatal(err)
			}
			line := sh.printf
			for j, r := range rows {
				name := ""
				if i == 0 && j == 0 {
					name = "drag-mid"
				}
				drag(r, runsAs(t, sh.name), name)
				line += sh.quote(paths[j]) + " "
				if err := term.WaitForText(strings.TrimSpace(line), uiTimeout); err != nil {
					t.Fatalf("after dropping %q the command line is not\n%s\n%v\n%s", r, line, err, term.Snapshot())
				}
			}
			frame("dropped-" + sh.name)
			// The drop kept terminal mode, so Enter goes to the shell.
			if err := term.SendKeys(tuitest.Enter); err != nil {
				t.Fatal(err)
			}
			want := make([]string, len(paths))
			for j, p := range paths {
				want[j] = "[" + p + "]"
			}
			if err := term.WaitFor(func(s tuitest.Screen) bool {
				for _, w := range want {
					if !screenHasLine(s, w) {
						return false
					}
				}
				return true
			}, uiTimeout); err != nil {
				t.Fatalf("%s did not read the names back as they are on disk: %v\n%s", sh.name, err, term.Snapshot())
			}
			frame("ran-" + sh.name)
			if _, err := os.Stat(filepath.Join(dir, "pwned")); !os.IsNotExist(err) {
				t.Fatalf("a dropped name ran as a command in %s: %v", sh.name, err)
			}

			// The path picker types a name by the same quoting rules.
			if sh.start == "" {
				clearPane(t)
			} else {
				if err := term.SendKeys(tuitest.Ctrl('l')); err != nil {
					t.Fatal(err)
				}
				time.Sleep(300 * time.Millisecond)
			}
			sendKeys(t, term, sh.printf, tuitest.Alt(";"))
			if err := term.WaitForText("╭─ ", uiTimeout); err != nil {
				t.Fatalf("alt+; did not open the path picker in %s: %v\n%s", sh.name, err, term.Snapshot())
			}
			sendKeys(t, term, "back")
			time.Sleep(300 * time.Millisecond)
			sendKeys(t, term, tuitest.Enter)
			picked := sh.printf + sh.quote(`back\slash.txt`)
			if err := term.WaitForText(picked, uiTimeout); err != nil {
				t.Fatalf("the path picker did not type %s in %s: %v\n%s", picked, sh.name, err, term.Snapshot())
			}
			sendKeys(t, term, tuitest.Enter)
			if err := term.WaitFor(func(s tuitest.Screen) bool { return screenHasLine(s, `[back\slash.txt]`) }, uiTimeout); err != nil {
				t.Fatalf("%s did not read the picked name back: %v\n%s", sh.name, err, term.Snapshot())
			}
			if sh.start != "" {
				if err := term.SendKeys("exit", tuitest.Enter); err != nil {
					t.Fatal(err)
				}
				// fish reads keys typed after exit with the exit, and drops
				// them when it ends. Type the next command only once sh shows
				// its prompt again.
				if err := term.WaitFor(shPromptBack, uiTimeout); err != nil {
					t.Fatalf("sh did not show its prompt after %s ended: %v\n%s", sh.name, err, term.Snapshot())
				}
				runInShell(t, term, "echo BACK\"\"sh", "BACKsh", uiTimeout)
			}
			leaveTerminalMode(t, term)
		})
		// A failed round can leave its shell running and the pane in terminal
		// mode. The rounds after it would fail for that reason alone.
		if !ok {
			t.Fatalf("the %s round failed, so the rounds after it do not run", sh.name)
		}
	}

	// I on a row is the same drop, from the keyboard, on the focused pane.
	t.Run("key", func(t *testing.T) {
		enterTerminalMode(t, term)
		clearPane(t)
		if err := term.SendKeys(`printf '<%s>\n' `); err != nil {
			t.Fatal(err)
		}
		leaveTerminalMode(t, term)
		sendKeys(t, term, "s")
		// A click on the row puts the rail's cursor there, as it did before
		// rows could be dragged.
		from := at["$(touch pwned)"]
		mouseClick(t, term, from[0], from[1], tuitest.MouseLeft, 0)
		sendKeys(t, term, "I")
		want := `printf '<%s>\n' ` + posixQuote(paths[1])
		if err := term.WaitForText(want, uiTimeout); err != nil {
			t.Fatalf("I did not paste the quoted path: %v\n%s", err, term.Snapshot())
		}
		enterTerminalMode(t, term)
		if err := term.SendKeys(tuitest.Enter); err != nil {
			t.Fatal(err)
		}
		if err := term.WaitFor(func(s tuitest.Screen) bool { return screenHasLine(s, "<"+paths[1]+">") }, uiTimeout); err != nil {
			t.Fatalf("the shell did not read the name back: %v\n%s", err, term.Snapshot())
		}
		frame("key-insert")
		if _, err := os.Stat(filepath.Join(dir, "pwned")); !os.IsNotExist(err) {
			t.Fatalf("the name ran as a command: %v", err)
		}
		leaveTerminalMode(t, term)
	})

	// A pane running ssh reads its input on another machine. The drop is
	// refused with the reason, and nothing is typed.
	t.Run("ssh refused", func(t *testing.T) {
		enterTerminalMode(t, term)
		runInShell(t, term, "clear; PATH="+fakeBin+":$PATH; echo SSH\"\"ON; "+standInEnv+"=read ssh", "SSHON", uiTimeout)
		row := "it's a file.txt"
		from := at[row]
		mousePress(t, term, from[0], from[1], tuitest.MouseLeft, 0)
		for i := 1; i <= 6; i++ {
			mouseMotion(t, term, from[0]+(paneCol-from[0])*i/6, from[1]+(paneRow-from[1])*i/6, tuitest.MouseLeft, 0)
		}
		if err := term.WaitForText("This pane runs ssh.", 2*uiTimeout); err != nil {
			mouseRelease(t, term, paneCol, paneRow, tuitest.MouseLeft, 0)
			t.Fatalf("the label did not refuse the ssh pane: %v\n%s", err, term.Snapshot())
		}
		frame("ssh-refused")
		mouseRelease(t, term, paneCol, paneRow, tuitest.MouseLeft, 0)
		time.Sleep(500 * time.Millisecond)
		if strings.Contains(term.Screen().Text(), dir+"/it") {
			t.Fatalf("the refused drop typed the path into the ssh pane:\n%s", term.Snapshot())
		}
		if err := term.SendKeys(tuitest.Ctrl('c')); err != nil {
			t.Fatal(err)
		}
		leaveTerminalMode(t, term)
	})

	// esc puts the row down: the release over the pane pastes nothing.
	t.Run("esc", func(t *testing.T) {
		enterTerminalMode(t, term)
		runInShell(t, term, "clear; echo ESC\"\"TEST", "ESCTEST", uiTimeout)
		row := "a b/"
		from := at[row]
		mousePress(t, term, from[0], from[1], tuitest.MouseLeft, 0)
		for i := 1; i <= 6; i++ {
			mouseMotion(t, term, from[0]+(paneCol-from[0])*i/6, from[1]+(paneRow-from[1])*i/6, tuitest.MouseLeft, 0)
		}
		if err := term.WaitFor(func(s tuitest.Screen) bool {
			txt := s.Text()
			return strings.Contains(txt, "a b/ →") || strings.Contains(txt, "a b/ ->")
		}, uiTimeout); err != nil {
			t.Fatalf("no label: %v\n%s", err, term.Snapshot())
		}
		if err := term.SendKeys(tuitest.Esc); err != nil {
			t.Fatal(err)
		}
		mouseRelease(t, term, paneCol, paneRow, tuitest.MouseLeft, 0)
		time.Sleep(500 * time.Millisecond)
		if strings.Contains(term.Screen().Text(), dir+"/a b") {
			t.Fatalf("a drag put down with esc still pasted:\n%s", term.Snapshot())
		}
		leaveTerminalMode(t, term)
	})

	alive(t, term, "after dragging rows into the pane")
}

// TestPastedPathReadsBackBehindTmux types names with the path picker into
// shells running behind tmux, where tuios reads tmux as the pane's program and
// cannot see the shell. fish reads \' and \\ inside single quotes as escapes,
// so in POSIX quotes a name with a backslash before a quote or another
// backslash, or ending in a backslash, reads back as another path, and the
// rest of the name becomes words on the command line.
//
// The rules:
//   - In fish behind tmux, each such name, picked, reads back exactly as it
//     is on disk, and after Enter no file named MARKER exists (the first name
//     would write it if fish read its tail as commands). The first name
//     dragged from the rail onto the pane reads back as its full path, with
//     no MARKER.
//   - In fish behind tmux, a name with only a quote and one with a lone
//     backslash read back exactly, and the second keeps its POSIX form on the
//     command line. A path picked under ~/ reads back expanded.
//   - In sh, a shell tuios names, before tmux starts, the three names read
//     back exactly and the command line holds each one's POSIX form.
//   - In bash behind the same tmux, the three names read back exactly, with
//     no MARKER.
//
// How this could pass wrongly, written down first:
//   - tmux drops the keys typed before it has its answers from the terminal,
//     and a line typed at a stale prompt proves nothing. Every prompt is
//     shown fresh by a probe whose output the shell has to compute.
//   - The read-back could match the command line. The printf prints each
//     name in angle brackets, which the command line does not hold, and the
//     row must have no echo before it.
//   - The line check could read an old row, or the rail, which lists the
//     names. It reads the last row that holds the printf, up to the pane's
//     border, and each name is told apart by its first letters.
//
// NEGATIVE CONTROL: on main, where every program tuios does not know gets
// POSIX quotes, fish behind tmux reads each of the three names back wrong and
// the first one writes MARKER, picked or dragged. See NEGATIVE_CONTROLS.md.
func TestPastedPathReadsBackBehindTmux(t *testing.T) {
	tmux, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("tmux is not installed")
	}
	needTool(t, "fish")
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	type fixture struct{ name, filter string }
	// The names fish reads wrong in POSIX quotes, in this order: fish reads
	// the POSIX form of the last one, 'ww\', as an open quote.
	misread := []fixture{{`zz\'; echo hi > MARKER; echo \'`, "zz"}, {`yy\\z`, "yy"}, {`ww\`, "ww"}}
	kept := []fixture{{"qq Bob's notes.txt", "Bob"}, {`qq a\b c.txt`, "c.txt"}}
	for _, f := range append(slices.Clone(misread), kept...) {
		if err := os.WriteFile(filepath.Join(dir, f.name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	marker := filepath.Join(dir, "MARKER")

	term, base := start(t, startOpts{daemonDefault: true, cols: 200, rows: 50})
	home := filepath.Join(xdgDir(base, "HOME"), "pickhome")
	if err := os.Mkdir(home, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "qq home.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	waitBoot(t, term)
	newWindow(t, term)
	waitWindowCount(t, term, 1, "opening a shell")
	enterTerminalMode(t, term)
	runInShell(t, term, "cd "+dir+" && clear && printf '\\033]7;file://%s\\033\\\\in-the-%s\\n' \"$PWD\" dir", "in-the-dir", uiTimeout)
	art := artifactDir(t)
	frame := func(name string) {
		t.Helper()
		saveArtifact(t, term, art, name)
		savePNG(t, term.Screen(), shot.XTermPalette(), art, name)
	}

	const printf = `printf '<%s>\n' `
	// lineAfterPrintf is what follows the printf on the last row of s
	// holding it, up to the pane's border: the command line being typed, not
	// the rail beside it, which lists the names.
	lineAfterPrintf := func(s tuitest.Screen) string {
		_, rows := s.Size()
		for r := rows - 1; r >= 0; r-- {
			if _, rest, ok := strings.Cut(s.Line(r), strings.TrimSpace(printf)); ok {
				rest, _, _ = strings.Cut(rest, "│")
				return strings.TrimSpace(rest)
			}
		}
		return ""
	}
	// printed is the last row of s holding prefix, from prefix up to the
	// pane's border: what the shell printed for a name, or "".
	printed := func(s tuitest.Screen, prefix string) string {
		_, rows := s.Size()
		for r := rows - 1; r >= 0; r-- {
			if _, rest, ok := strings.Cut(s.Line(r), prefix); ok {
				rest, _, _ = strings.Cut(rest, "│")
				return prefix + strings.TrimSpace(rest)
			}
		}
		return ""
	}
	// boxText is the text inside the picker's box, or "" when it is shut.
	boxText := func(s tuitest.Screen) string {
		c, r := pathPickerCorner(s)
		if c < 0 {
			return ""
		}
		right := gridCellAfter(s, r, c, "╮")
		_, rows := s.Size()
		var b strings.Builder
		for y := r; y < rows && right > c; y++ {
			for x := c; x <= right; x++ {
				b.WriteString(s.Cell(x, y).Content)
			}
			b.WriteByte('\n')
			if s.Cell(c, y).Content == "╰" {
				break
			}
		}
		return b.String()
	}
	// filter types the fixture's filter and waits for the box to list it
	// and no other fixture.
	filter := func(f fixture) func() {
		return func() {
			sendKeys(t, term, f.filter)
			if err := term.WaitFor(func(s tuitest.Screen) bool {
				box := boxText(s)
				for _, o := range append(slices.Clone(misread), kept...) {
					if strings.Contains(box, o.filter) != (o == f) {
						return false
					}
				}
				return true
			}, uiTimeout); err != nil {
				t.Fatalf("the filter %q did not narrow the list: %v\n%s", f.filter, err, term.Snapshot())
			}
		}
	}
	// pick returns a paste that types the printf, opens the picker, lets
	// choose pick a row, and accepts it.
	pick := func(choose func()) func() {
		return func() {
			t.Helper()
			sendKeys(t, term, printf, tuitest.Alt(";"))
			if err := term.WaitForText("╭─ ", uiTimeout); err != nil {
				t.Fatalf("alt+; did not open the path picker: %v\n%s", err, term.Snapshot())
			}
			choose()
			sendKeys(t, term, tuitest.Enter)
			if err := term.WaitFor(func(s tuitest.Screen) bool { return !strings.Contains(s.Text(), "╭─ ") }, uiTimeout); err != nil {
				t.Fatalf("Enter did not close the path picker:\n%s", term.Snapshot())
			}
		}
	}
	// noMarker reports whether MARKER is absent, and removes it so the next
	// line starts without it.
	noMarker := func() bool {
		t.Helper()
		_, err := os.Stat(marker)
		if err := os.Remove(marker); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if _, err := os.Stat(marker); !os.IsNotExist(err) {
			t.Fatalf("MARKER is still there: %v", err)
		}
		return os.IsNotExist(err)
	}
	// readBack runs one command line: paste puts the name after the printf,
	// the line must then be exactly text when text is not empty, Enter runs
	// it, and the shell must print want with no MARKER left after a fresh
	// prompt. What went wrong is one error line.
	readBack := func(shell string, f fixture, paste func(), text, want string, prompt func()) {
		t.Helper()
		paste()
		var wrong []string
		if err := term.WaitFor(func(s tuitest.Screen) bool { return strings.Contains(lineAfterPrintf(s), f.filter) }, uiTimeout); err != nil {
			wrong = append(wrong, "it was not typed at the prompt")
		}
		if text != "" {
			if err := term.WaitFor(func(s tuitest.Screen) bool { return lineAfterPrintf(s) == text }, uiTimeout); err != nil {
				wrong = append(wrong, fmt.Sprintf("the command line holds %s, not %s", lineAfterPrintf(term.Screen()), text))
			}
		}
		sendKeys(t, term, tuitest.Enter)
		if err := term.WaitFor(func(s tuitest.Screen) bool { return screenHasLine(s, want) }, uiTimeout); err != nil {
			got := printed(term.Screen(), want[:strings.Index(want, f.filter)+len(f.filter)])
			if got == "" {
				got = "nothing"
			}
			wrong = append(wrong, fmt.Sprintf("it read back as %s, not %s", got, want))
			sendKeys(t, term, tuitest.Ctrl('c'))
		}
		prompt()
		if !noMarker() {
			wrong = append(wrong, "after Enter a file named MARKER exists")
		}
		if len(wrong) > 0 {
			t.Errorf("%s, %q: %s", shell, f.name, strings.Join(wrong, "; "))
			return
		}
		t.Logf("%s read back %s", shell, want)
	}

	// sh is named, so the three names paste with POSIX quotes there.
	lines := 0
	shPrompt := func() {
		t.Helper()
		lines++
		m := fmt.Sprintf("SHLINE%d", lines)
		runInShell(t, term, "echo "+splitMarker(m), m, uiTimeout)
	}
	shPrompt()
	for _, f := range misread {
		readBack("sh", f, pick(filter(f)), posixQuote(f.name), "<"+f.name+">", shPrompt)
	}
	frame("sh-read-back")

	// fish behind a tmux of its own: its own server, no user config.
	server := "tuios-e2e-pickquote-" + strconv.Itoa(os.Getpid())
	t.Cleanup(func() { _ = exec.Command(tmux, "-L", server, "kill-server").Run() })
	sendKeys(t, term, tmux+" -L "+server+" -f /dev/null new-session 'fish --no-config'", tuitest.Enter)
	if err := term.WaitForText("0:fish", 3*uiTimeout); err != nil {
		t.Fatalf("setup: fish behind tmux did not start: %v\n%s", err, term.Snapshot())
	}
	// ready shows a fresh prompt: a probe with a new number each time, a sum
	// the shell computes. The probe is typed again after ctrl+c, because
	// tmux drops the keys it reads before the terminal has answered its
	// questions.
	probe := 1
	ready := func(command string, tries int) {
		t.Helper()
		probe++
		want := fmt.Sprintf("READY-%d", 40+probe)
		for try := 1; ; try++ {
			sendKeys(t, term, fmt.Sprintf(command, probe), tuitest.Enter)
			err := term.WaitForText(want, uiTimeout)
			if err == nil {
				return
			}
			if try == tries {
				t.Fatalf("setup: the shell showed no fresh prompt (%s): %v\n%s", want, err, term.Snapshot())
			}
			sendKeys(t, term, tuitest.Ctrl('c'))
		}
	}
	// fish has no $((...)), so its sum is math's.
	const fishProbe = "echo READY-(math 40+%d)"
	fishPrompt := func() { t.Helper(); ready(fishProbe, 2) }
	ready(fishProbe, 3)

	for _, f := range kept {
		text := ""
		if f.name == `qq a\b c.txt` {
			// Only the names fish reads wrong change form.
			text = posixQuote(f.name)
		}
		readBack("fish behind tmux", f, pick(filter(f)), text, "<"+f.name+">", fishPrompt)
	}
	fromHome := func() {
		sendKeys(t, term, "~/")
		if err := term.WaitForText("pickhome/", uiTimeout); err != nil {
			t.Fatalf("~/ did not list the home folder: %v\n%s", err, term.Snapshot())
		}
		sendKeys(t, term, "pickhome/")
		if err := term.WaitForText("qq home.txt", uiTimeout); err != nil {
			t.Fatalf("the picker did not walk into ~/pickhome: %v\n%s", err, term.Snapshot())
		}
	}
	readBack("fish behind tmux", fixture{"~/pickhome/qq home.txt", "qq home"}, pick(fromHome), "",
		"<"+filepath.Join(home, "qq home.txt")+">", fishPrompt)
	for _, f := range misread {
		readBack("fish behind tmux", f, pick(filter(f)), "", "<"+f.name+">", fishPrompt)
	}
	frame("fish-read-back")

	// A drag from the rail onto the pane goes through the same quoting.
	dragged := misread[0]
	drag := func() {
		t.Helper()
		sendKeys(t, term, tuitest.Ctrl('l'), printf)
		if err := term.WaitFor(func(s tuitest.Screen) bool {
			return strings.Count(s.Text(), strings.TrimSpace(printf)) == 1
		}, uiTimeout); err != nil {
			t.Fatalf("setup: fish did not show a clear command line for the drag:\n%s", term.Snapshot())
		}
		leaveTerminalMode(t, term)
		toggleSidebarViaPalette(t, term)
		if err := term.WaitForText(dragged.filter+`\'`, uiTimeout); err != nil {
			t.Fatalf("setup: the rail did not list %q: %v\n%s", dragged.name, err, term.Snapshot())
		}
		enterTerminalMode(t, term)
		scr := term.Screen()
		col, row, _ := findOnGrid(scr, dragged.filter+`\'`)
		cols, rows := scr.Size()
		paneCol, paneRow := cols*3/4, rows/2
		if col > cols/2 {
			paneCol = cols / 4
		}
		mousePress(t, term, col, row, tuitest.MouseLeft, 0)
		for i := 1; i <= 6; i++ {
			mouseMotion(t, term, col+(paneCol-col)*i/6, row+(paneRow-row)*i/6, tuitest.MouseLeft, 0)
		}
		// The label names the program in the pane; text may follow it.
		if err := term.WaitForText("(tmux", uiTimeout); err != nil {
			mouseRelease(t, term, paneCol, paneRow, tuitest.MouseLeft, 0)
			t.Fatalf("the label never named tmux while dragging %q onto the pane: %v\n%s", dragged.name, err, term.Snapshot())
		}
		mouseRelease(t, term, paneCol, paneRow, tuitest.MouseLeft, 0)
	}
	readBack("fish behind tmux, dragged", dragged, drag, "", "<"+filepath.Join(dir, dragged.name)+">", fishPrompt)
	frame("dragged")

	// bash, a POSIX shell, behind the same tmux in a window of its own.
	if _, err := exec.LookPath("bash"); err != nil {
		t.Log("bash is not installed; its block is skipped")
	} else {
		if out, err := exec.Command(tmux, "-L", server, "new-window", "-c", dir, "bash --norc --noprofile").CombinedOutput(); err != nil {
			t.Fatalf("setup: tmux did not open a bash window: %v\n%s", err, out)
		}
		const bashProbe = "echo READY-$((40+%d))"
		ready(bashProbe, 3)
		for _, f := range misread {
			readBack("bash behind tmux", f, pick(filter(f)), "", "<"+f.name+">", func() { t.Helper(); ready(bashProbe, 2) })
		}
		frame("bash-read-back")
	}
	alive(t, term, "after typing names behind tmux")
}

// dragRingUp reports whether a drop target's frame is on screen: the heavy
// corner the frame is drawn with, which no pane border uses.
func dragRingUp(s tuitest.Screen) bool {
	_, _, ok := dragRingCorner(s)
	return ok
}

// dragRingCorner is the cell of the target frame's top-left corner.
func dragRingCorner(s tuitest.Screen) (int, int, bool) {
	cols, rows := s.Size()
	for r := range rows {
		for c := range cols {
			if s.Cell(c, r).Content == "┏" {
				return c, r, true
			}
		}
	}
	return 0, 0, false
}

// checkDragLooks holds the mid-drag frame to what a person must see: a heavy
// frame on the target pane, and the carried row drawn apart from the other
// rows of the listing.
func checkDragLooks(t *testing.T, term *tuitest.Terminal, at map[string][2]int, held string) {
	t.Helper()
	s := term.Screen()
	if !dragRingUp(s) {
		t.Fatalf("no frame on the target pane mid-drag:\n%s", term.Snapshot())
	}
	var other string
	for name := range at {
		if name != held && !strings.HasSuffix(name, "/") && !strings.HasSuffix(held, "/") {
			other = name
			break
		}
	}
	if other == "" {
		return
	}
	h, o := s.Cell(at[held][0], at[held][1]), s.Cell(at[other][0], at[other][1])
	if h.Fg == o.Fg && h.Bg == o.Bg && h.Underline == o.Underline && h.Reverse == o.Reverse {
		t.Fatalf("the carried row %q looks like %q mid-drag:\n%s", held, other, term.Snapshot())
	}
}

// TestRailFileDragAt16Colours drags a row on a 16 colour terminal, where the
// accent is only an ANSI slot. The target frame must be in reverse video and
// the carried row underlined, the palette's cursor attributes at that depth.
func TestRailFileDragAt16Colours(t *testing.T) {
	dir := fileViewFixture(t)
	term, _ := start(t, startOpts{daemonDefault: true, cols: 160, rows: 40, env: []string{"TERM=xterm", "COLORTERM="}})
	waitBoot(t, term)
	newWindow(t, term)
	waitWindowCount(t, term, 1, "opening a shell")
	enterTerminalMode(t, term)
	runInShell(t, term, "cd "+dir+" && printf '\\033]7;file://%s\\033\\\\%s\\n' \"$PWD\" lis\"\"ted", "listed", uiTimeout)
	leaveTerminalMode(t, term)
	toggleSidebarViaPalette(t, term)
	waitForAll(t, term, uiTimeout, "the listing", "brief.txt", "zulu/")
	col, row, _ := findOnGrid(term.Screen(), "brief.txt")
	paneCol := 120
	if col > 80 {
		paneCol = 40
	}
	mousePress(t, term, col, row, tuitest.MouseLeft, 0)
	for i := 1; i <= 6; i++ {
		mouseMotion(t, term, col+(paneCol-col)*i/6, row+(20-row)*i/6, tuitest.MouseLeft, 0)
	}
	if err := term.WaitFor(dragRingUp, uiTimeout); err != nil {
		mouseRelease(t, term, paneCol, 20, tuitest.MouseLeft, 0)
		t.Fatalf("no target frame at 16 colours: %v\n%s", err, term.Snapshot())
	}
	s := term.Screen()
	art := artifactDir(t)
	saveArtifact(t, term, art, "drag-16")
	savePNG(t, s, shot.XTermPalette(), art, "drag-16")
	rc, rr, _ := dragRingCorner(s)
	if !s.Cell(rc, rr).Reverse {
		t.Errorf("the target frame is not in reverse video at 16 colours:\n%s", term.Snapshot())
	}
	if !s.Cell(col, row).Underline {
		t.Errorf("the carried row is not underlined at 16 colours:\n%s", term.Snapshot())
	}
	if err := term.SendKeys(tuitest.Esc); err != nil {
		t.Fatal(err)
	}
	mouseRelease(t, term, paneCol, 20, tuitest.MouseLeft, 0)
	if err := term.WaitFor(func(s tuitest.Screen) bool { return !dragRingUp(s) && !s.Cell(col, row).Underline }, uiTimeout); err != nil {
		t.Fatalf("esc left the frame or the mark up:\n%s", term.Snapshot())
	}
	alive(t, term, "after a drag at 16 colours")
}

// quickLookFixture is a folder with one file of each kind quick look draws:
// code, Markdown, a picture, a file that is not text, and a text longer than
// the preview keeps. The names sort in the order the test walks them. Behind
// them are a picture larger than the panel, enough small ones to pass what
// tuios leaves on a host, and a PDF, for TestRailQuickLookKittyPicture.
func quickLookFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	var long strings.Builder
	for i := range 6000 {
		fmt.Fprintf(&long, "row %d\n", i+1)
	}
	img := image.NewRGBA(image.Rect(0, 0, 64, 32))
	for y := range 32 {
		for x := range 64 {
			img.Set(x, y, color.RGBA{uint8(x * 4), uint8(y * 8), 160, 255})
		}
	}
	var pic bytes.Buffer
	if err := png.Encode(&pic, img); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"big.txt":   long.String(),
		"blob.bin":  "\x00\x01\x02\x03binary",
		"main.go":   "package main\n\nimport \"fmt\"\n\n// main says hello.\nfunc main() {\n\tfmt.Println(\"hello\")\n}\n",
		"notes.md":  "# Quick look notes\n\nSome **bold** words.\n\n- first point\n- second point\n",
		"pic.png":   pic.String(),
		"tall.png":  string(gradientPNG(t, 800, 1100)),
		"zpage.pdf": string(minimalPDF()),
	}
	// Longer than one window, so moving through it reads more of the file. The
	// row in the text and its line number must agree.
	var log strings.Builder
	for i := range quickLookLogLines {
		fmt.Fprintf(&log, "row %d %s\n", i+1, strings.Repeat("x", 190))
	}
	files["zzlong.log"] = log.String()
	for i := range quickLookWalked {
		files[fmt.Sprintf("walk%02d.png", i)] = string(gradientPNG(t, 64+i, 32))
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// quickLookLogLines is the lines of the fixture's log, about 1.2 MB.
const quickLookLogLines = 6000

// quickLookWalked is how many small pictures the fixture holds: more than the
// previews leave on a host.
const quickLookWalked = 10

// quickLookShows waits for every marker in want to be on screen and none in
// not, and saves the frame under name.
func quickLookShows(t *testing.T, term *tuitest.Terminal, name, why string, want, not []string) {
	t.Helper()
	railLists(t, term, why, want, not)
	copiesFrame(t, term, name)
}

// TestRailQuickLook is idea 5 of the files plan: space on a row of the
// rail's files section shows the file, the preview follows j and k, and
// space or esc closes it.
//
// How this could pass wrongly, written down first:
//   - The text could be on screen in the pane. Nothing the test waits for
//     is printed in the pane: the shell only cds.
//   - The code could be drawn plain. The keyword "package" and the name
//     after it must be drawn in two different colours.
//   - The Markdown could be drawn as its source. The heading must show
//     without its "#", and the bold word without its stars.
//   - The picture could be a blank box. The box must hold block glyphs in
//     more than a few colours.
//   - j could reopen the preview rather than move it, or move the rail's
//     cursor and leave the preview behind. Each step names the new file in
//     the panel's title and shows that file's content.
//
// NEGATIVE CONTROL: with quickLookFetch returning nil for a file, the
// preview stays on "Reading" and the wait for main.go's content times out.
func TestRailQuickLook(t *testing.T) {
	// Block glyphs at truecolor: the tier a host without kitty graphics
	// gets, and the one a frame of the grid can show.
	// TestRailQuickLookKittyPicture covers the other tier.
	term, _ := quickLookListed(t,
		[]string{"TUIOS_KITTY_GRAPHICS=0", "TERM=xterm-256color", "COLORTERM=truecolor"}, nil)

	// The files menu's Preview from a pane, before the rail ever had the
	// keyboard. The cursor has no file row to come back to, so this is the
	// case where the preview used to close in the frame it opened.
	enterTerminalMode(t, term)
	// clear keeps the fixture's path out of the frame.
	runInShell(t, term, "clear; echo ready-$((40+5))", "ready-45", uiTimeout)
	quickLookMenuPreview(t, term, "main.go")
	quickLookShows(t, term, "quick-look-menu-from-pane", "Preview from a pane did not show the row the menu was opened on",
		[]string{"main.go ", "package main", "8 lines"}, []string{"Copy path"})
	// The rail has the keyboard and its cursor is on the row: j goes on from it.
	sendKeys(t, term, "j")
	quickLookShows(t, term, "quick-look-menu-from-pane-follow", "after Preview from a pane, j did not move the preview",
		[]string{"notes.md ", "Quick look notes"}, []string{"package main"})
	// esc closes it and gives the keyboard back: the next keys reach the shell,
	// with no key to enter terminal mode again.
	sendKeys(t, term, tuitest.Esc)
	railLists(t, term, "esc did not close the preview", nil, []string{"Quick look notes"})
	runInShell(t, term, "echo back-$((40+4))", "back-44", uiTimeout)
	leaveTerminalMode(t, term)
	quickLookFocusRail(t, term, "main.go")

	// Code: highlighted, with line numbers.
	sendKeys(t, term, " ")
	// space opens the preview and does nothing else: no path is copied.
	quickLookShows(t, term, "quick-look-go", "space did not show main.go",
		[]string{"main.go ", "package main", "fmt.Println", "8 lines"}, []string{"Copied the path."})
	s := term.Screen()
	kc, kr, ok := findOnGrid(s, "package main")
	if !ok {
		t.Fatalf("no code on screen:\n%s", term.Snapshot())
	}
	if kw, name := s.Cell(kc, kr).Fg, s.Cell(kc+len("package "), kr).Fg; kw == name {
		t.Errorf("ASSERTION: the keyword and the name are the same colour %+v: the code is not highlighted", kw)
	}

	// j: the next file, Markdown, laid out.
	sendKeys(t, term, "j")
	quickLookShows(t, term, "quick-look-md", "j did not move the preview to notes.md",
		[]string{"notes.md ", "Quick look notes", "Markdown", "first point"},
		[]string{"# Quick look", "**bold**", "package main"})

	// j: the picture, as block glyphs on this terminal.
	sendKeys(t, term, "j")
	quickLookShows(t, term, "quick-look-png", "j did not move the preview to pic.png",
		[]string{"pic.png ", "Image", "64 x 32"}, []string{"Quick look notes"})
	if err := term.WaitFor(func(s tuitest.Screen) bool { return pictureColours(s) >= 8 }, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the picture was not drawn as glyphs in colour (%d colours): %v\n%s", pictureColours(term.Screen()), err, term.Snapshot())
	}
	// Half blocks only: a finer set picks a shape per cell and draws the
	// smooth gradient as a checker.
	if q := quadrantCells(term.Screen()); q > 0 {
		t.Errorf("ASSERTION: the picture has %d quadrant glyphs; the preview draws half blocks", q)
	}
	copiesFrame(t, term, "quick-look-png")
	// This host has no kitty graphics, so the picture does not zoom: + and
	// the wheel over it change nothing, and the footer names no zoom.
	sendKeys(t, term, "+")
	if px, py, ok := findOnGrid(term.Screen(), "64 x 32"); ok {
		wheelAt(t, term, px, py+4, tuitest.MouseWheelUp, 2)
	}
	stayTrue(t, "a host with no kitty graphics zoomed the picture", 500*time.Millisecond, func() (bool, string) {
		s := term.Screen()
		return !strings.Contains(s.Text(), "zoom") && strings.Contains(s.Text(), "64 x 32") && pictureColours(s) >= 8, term.Snapshot()
	})

	// k three times: past notes.md and main.go to the file that is not text.
	sendKeys(t, term, "k", "k", "k")
	quickLookShows(t, term, "quick-look-binary", "the preview of a binary file",
		[]string{"blob.bin ", "00000000  00 01 02 03"}, []string{"64 x 32"})
	sendKeys(t, term, "k")
	quickLookShows(t, term, "quick-look-long", "the preview of a long file",
		[]string{"big.txt ", "6000 lines", "row 1"}, nil)

	// space closes; space opens again; esc closes and keeps the rail.
	sendKeys(t, term, " ")
	railLists(t, term, "space did not close the preview", nil, []string{"6000 lines"})
	sendKeys(t, term, " ")
	railLists(t, term, "space did not open the preview again", []string{"6000 lines"}, nil)
	sendKeys(t, term, tuitest.Esc)
	railLists(t, term, "esc did not close the preview", nil, []string{"6000 lines"})
	sendKeys(t, term, " ")
	railLists(t, term, "after esc the rail lost the keyboard", []string{"6000 lines"}, nil)

	// The files menu's Preview row shows the row the menu was opened on, and
	// the cursor moves there from big.txt.
	sendKeys(t, term, tuitest.Esc)
	railLists(t, term, "esc did not close the preview", nil, []string{"6000 lines"})
	quickLookMenuPreview(t, term, "main.go")
	quickLookShows(t, term, "quick-look-menu-preview", "Preview did not show the row the menu was opened on",
		[]string{"main.go ", "package main", "8 lines"}, []string{"6000 lines", "Preview"})
	// Back on the keyboard, the preview follows the cursor from that row.
	sendKeys(t, term, "j")
	quickLookShows(t, term, "quick-look-menu-follow", "after Preview, j did not move the preview",
		[]string{"notes.md ", "Quick look notes"}, []string{"package main"})
	// The rail had the keyboard before Preview, so esc leaves it there.
	sendKeys(t, term, tuitest.Esc)
	railLists(t, term, "esc did not close the preview", nil, []string{"Quick look notes"})
	sendKeys(t, term, " ")
	railLists(t, term, "after Preview and esc the rail lost the keyboard", []string{"Quick look notes"}, nil)

	// A click on a file opens quick look. Shift+click copies the path and opens
	// nothing. A press that moves past the drag threshold is a drag, even when
	// it ends in the rail, and its release opens nothing.
	sendKeys(t, term, tuitest.Esc)
	railLists(t, term, "esc did not close the preview", nil, []string{"Quick look notes"})
	mcol, mrow, ok := findOnGrid(term.Screen(), "main.go")
	if !ok {
		t.Fatalf("no main.go row:\n%s", term.Snapshot())
	}
	mouseClick(t, term, mcol, mrow, tuitest.MouseLeft, 0)
	quickLookShows(t, term, "quick-look-click", "a click on main.go did not open quick look",
		[]string{"main.go ", "package main"}, []string{"Copied the path."})
	sendKeys(t, term, tuitest.Esc)
	railLists(t, term, "esc did not close the preview", nil, []string{"package main"})
	ncol, nrow, ok := findOnGrid(term.Screen(), "notes.md")
	if !ok {
		t.Fatalf("no notes.md row:\n%s", term.Snapshot())
	}
	mouseClick(t, term, ncol, nrow, tuitest.MouseLeft, tuitest.ModShift)
	clickNoteGone(t, term)
	railLists(t, term, "shift+click on notes.md opened quick look", nil, []string{"Quick look notes"})
	mousePress(t, term, mcol, mrow, tuitest.MouseLeft, 0)
	// Six rows down: past the drag threshold of five cells, still in the rail.
	mouseMotion(t, term, mcol, mrow+6, tuitest.MouseLeft, 0)
	mouseRelease(t, term, mcol, mrow+6, tuitest.MouseLeft, 0)
	// space toggles the preview on the cursor's row. It opens one only when
	// the drag opened none, and keys are read in order.
	sendKeys(t, term, " ")
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		txt := s.Text()
		return strings.Contains(txt, "package main") || strings.Contains(txt, "Quick look notes")
	}, uiTimeout); err != nil {
		copiesFrame(t, term, "quick-look-drag-failed")
		t.Fatalf("ASSERTION: a drag in the rail opened quick look, so space closed it: %v\n%s", err, term.Snapshot())
	}

	// The preview takes no key from the pane: once the rail lets go, keys
	// reach the shell, and the preview is gone.
	sendKeys(t, term, tuitest.Esc, tuitest.Esc)
	railLists(t, term, "leaving the rail did not close the preview", nil, []string{"Quick look notes"})
	enterTerminalMode(t, term)
	runInShell(t, term, "echo typed-$((40+2))", "typed-42", uiTimeout)
	alive(t, term, "after quick look")
}

// TestQuickLookMovesOnAResize keeps quick look centred in the panes' columns
// when the terminal is resized under it. The screen is wide enough that the
// panel is at its widest before and after, so it moves and keeps its size.
//
// NEGATIVE CONTROL: with panelCenterX returning the rail's edge, so the
// panel's left edge does not depend on the screen's width, the panel stays
// where it was.
func TestQuickLookMovesOnAResize(t *testing.T) {
	term, _ := quickLookListed(t, nil, nil)
	quickLookFocusRail(t, term, "main.go")
	sendKeys(t, term, " ")
	railLists(t, term, "space did not show main.go", []string{"main.go ", "package main", "8 lines"}, nil)

	// panel is the panel's left column and width, read off its top frame,
	// which holds the title.
	panel := func(s tuitest.Screen) (x, w int, ok bool) {
		const title = " main.go "
		cols, rows := s.Size()
		for r := range rows {
			for c := 0; c+2+len(title) < cols; c++ {
				h := s.Cell(c+1, r).Content
				if h == "" || h == " " || !gridMatchesAt(s, c+2, r, title) {
					continue
				}
				e := c + 2 + len(title)
				for e < cols && s.Cell(e, r).Content == h {
					e++
				}
				if e > c+2+len(title) && e < cols {
					return c, e - c + 1, true
				}
			}
		}
		return 0, 0, false
	}
	// await waits for the panel to be on screen with cond true of it, and
	// returns its place.
	await := func(why string, cond func(x, w int) bool) (int, int) {
		t.Helper()
		var x, w int
		var ok bool
		if err := term.WaitFor(func(s tuitest.Screen) bool {
			x, w, ok = panel(s)
			return ok && cond(x, w)
		}, uiTimeout); err != nil {
			if !ok {
				t.Fatalf("ASSERTION: %s: quick look is not on screen: %v\n%s", why, err, term.Snapshot())
			}
			t.Fatalf("ASSERTION: %s: the panel's left edge is at %d, %d wide: %v\n%s", why, x, w, err, term.Snapshot())
		}
		return x, w
	}
	resize := func(cols int) {
		t.Helper()
		if err := term.Resize(cols, 40); err != nil {
			t.Fatalf("resize to %d columns: %v", cols, err)
		}
	}

	_, narrow := await("quick look at 140 columns", func(int, int) bool { return true })
	resize(260)
	wide, width := await("after a resize to 260 columns the panel did not widen",
		func(_, w int) bool { return w != narrow })

	resize(240)
	moved, w := await("after a resize from 260 to 240 columns the panel did not move",
		func(x, _ int) bool { return x != wide })
	copiesFrame(t, term, "quick-look-resized")
	if w != width {
		t.Errorf("ASSERTION: a resize from 260 to 240 columns took the panel from %d to %d wide (left edge %d to %d)", width, w, wide, moved)
	}
}

// quickLookStart lists the quick look fixture in the rail, gives the rail
// the keyboard and puts its cursor on the row named first.
func quickLookStart(t *testing.T, first string, env []string, out *lockedBuffer) (*tuitest.Terminal, string) {
	t.Helper()
	term, dir := quickLookListed(t, env, out)
	quickLookFocusRail(t, term, first)
	return term, dir
}

// quickLookMenuPreview right-clicks the row named name and picks Preview.
func quickLookMenuPreview(t *testing.T, term *tuitest.Terminal, name string) {
	t.Helper()
	col, row, ok := findOnGrid(term.Screen(), name)
	if !ok {
		t.Fatalf("no %s row:\n%s", name, term.Snapshot())
	}
	mouseClick(t, term, col, row, tuitest.MouseRight, 0)
	railLists(t, term, "the files menu has no Preview row", []string{"Preview", "Copy path"}, nil)
	copiesFrame(t, term, "quick-look-menu")
	col, row, ok = findOnGrid(term.Screen(), "Preview")
	if !ok {
		t.Fatalf("no Preview row:\n%s", term.Snapshot())
	}
	mouseClick(t, term, col, row, tuitest.MouseLeft, 0)
}

// quickLookListed lists the quick look fixture in the rail and leaves the
// keyboard with the panes, in window mode. The rail has not had it yet.
func quickLookListed(t *testing.T, env []string, out *lockedBuffer) (*tuitest.Terminal, string) {
	t.Helper()
	term, dir, _ := quickLookListedBase(t, env, out)
	return term, dir
}

// quickLookListedBase is quickLookListed that also returns the client's config
// base, for a test that installs a plugin.
func quickLookListedBase(t *testing.T, env []string, out *lockedBuffer) (*tuitest.Terminal, string, string) {
	t.Helper()
	opts := startOpts{cols: 140, rows: 40, env: env}
	if out != nil {
		opts.out = out
	}
	return quickLookListedIn(t, "", opts)
}

// quickLookListedIn is quickLookListedBase with a config and a client of its
// own size.
func quickLookListedIn(t *testing.T, cfg string, opts startOpts) (*tuitest.Terminal, string, string) {
	t.Helper()
	dir := quickLookFixture(t)
	base := t.TempDir()
	if cfg != "" {
		writeConfig(t, base, cfg)
	}
	term := startIn(t, base, opts)
	waitBoot(t, term)
	newWindow(t, term)
	waitWindowCount(t, term, 1, "opening a shell for the listing")
	enterTerminalMode(t, term)
	runInShell(t, term, "cd "+dir+" && printf '\\033]7;file://%s\\033\\\\%s\\n' \"$PWD\" lis\"\"ted", "listed", uiTimeout)
	leaveTerminalMode(t, term)
	toggleSidebarViaPalette(t, term)
	waitForAll(t, term, uiTimeout, "the listing", "main.go", "notes.md", "pic.png")
	return term, dir, base
}

// quickLookFocusRail gives the rail the keyboard and puts its cursor on the
// row named first.
func quickLookFocusRail(t *testing.T, term *tuitest.Terminal, first string) {
	t.Helper()
	sendKeys(t, term, "s")
	col, row, ok := findOnGrid(term.Screen(), first)
	if !ok {
		t.Fatalf("no %s row:\n%s", first, term.Snapshot())
	}
	mouseClick(t, term, col, row, tuitest.MouseLeft, tuitest.ModCtrl)
	clickNoteGone(t, term)
}

// kittyPlaceRe is a kitty placement of a picture the previews uploaded.
var kittyPlaceRe = regexp.MustCompile(`\x1b_Ga=p,i=(\d+),p=\d+,c=(\d+),r=(\d+),`)

// quickLookRowLine is a row of the fixture's log with its line number.
var quickLookRowLine = regexp.MustCompile(`(\d+)\s+row (\d+) x`)

// quickLookTopRow waits for the log's rows to be on screen, each with its own
// line number, and returns the first. A window joined in the wrong place, or
// a line number that lost count, gives a row and a number that differ.
func quickLookTopRow(t *testing.T, term *tuitest.Terminal, why string, ok func(row int) bool) int {
	t.Helper()
	top := 0
	var bad string
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		top, bad = 0, ""
		for _, m := range quickLookRowLine.FindAllStringSubmatch(s.Text(), -1) {
			if m[1] != m[2] {
				bad = m[0]
				return false
			}
			if top == 0 {
				top, _ = strconv.Atoi(m[2])
			}
		}
		return top > 0 && ok(top)
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: %s: the first row is %d (a row and a number differ: %q): %v\n%s", why, top, bad, err, term.Snapshot())
	}
	return top
}

// quickLookLitCells counts the cells of text on screen drawn on another ground
// than the cells beside them.
func quickLookLitCells(s tuitest.Screen, text string) int {
	col, row, ok := findOnGrid(s, text)
	if !ok {
		return 0
	}
	base := s.Cell(col+len(text)+2, row).Bg
	n := 0
	for i := range len(text) {
		if s.Cell(col+i, row).Bg != base {
			n++
		}
	}
	return n
}

// TestQuickLookLightsAMatchAtEachDepth searches at truecolor, 256 and 16 colours.
// A match that lit only at truecolor would be a search with no answer on the
// others.
func TestQuickLookLightsAMatchAtEachDepth(t *testing.T) {
	for _, d := range []struct {
		name string
		env  []string
	}{
		{"truecolor", []string{"TUIOS_KITTY_GRAPHICS=0", "TERM=xterm-256color", "COLORTERM=truecolor"}},
		{"256", []string{"TUIOS_KITTY_GRAPHICS=0", "TERM=xterm-256color", "COLORTERM="}},
		{"16", []string{"TUIOS_KITTY_GRAPHICS=0", "TERM=xterm", "COLORTERM="}},
	} {
		t.Run(d.name, func(t *testing.T) {
			term, _ := quickLookStart(t, "zzlong.log", d.env, nil)
			sendKeys(t, term, " ")
			railLists(t, term, "space did not show the log", []string{"zzlong.log ", "row 1 x"}, nil)
			sendKeys(t, term, tuitest.Tab, "/", "row 12 x", tuitest.Enter)
			railLists(t, term, "the search did not end", []string{"/ row 12 x", "n next"}, nil)
			if err := term.WaitFor(func(s tuitest.Screen) bool { return quickLookLitCells(s, "row 12 x") == len("row 12 x") }, uiTimeout); err != nil {
				t.Errorf("ASSERTION: at %s the match has %d of %d cells lit: %v", d.name, quickLookLitCells(term.Screen(), "row 12 x"), len("row 12 x"), err)
			}
			saveCockpitFrames(t, term, "quick-look-search-"+d.name)
		})
	}
}

// TestQuickLookMovesInsideAFile walks a log longer than a window. J and K move
// half a page and keep j and k on the list. The text goes on past the first
// window and back to the start, with each row beside its own number, across
// windows that were let go. Tab goes inside, where plain keys act on the file, d
// does not reach the rail's delete, and esc comes back. f fills the panes.
//
// How this could pass wrongly: a test that only looked for a row far down the
// file would pass with a window read twice or skipped. So the test compares each
// row to its line number. And since the file's rows hold their own numbers, a
// jump to the end has to show the last row of the file, not the end of a window.
func TestQuickLookMovesInsideAFile(t *testing.T) {
	term, dir := quickLookStart(t, "zzlong.log", []string{"TUIOS_KITTY_GRAPHICS=0"}, nil)
	sendKeys(t, term, " ")
	railLists(t, term, "space did not show the log", []string{"zzlong.log ", "go inside", "Line 1 ", "0%"}, nil)
	quickLookTopRow(t, term, "the log's first page", func(r int) bool { return r == 1 })
	copiesFrame(t, term, "quick-look-log-start")

	// J: half a page, with the list where it was.
	sendKeys(t, term, "J")
	half := quickLookTopRow(t, term, "J did not move half a page", func(r int) bool { return r > 1 })
	if half < 5 {
		t.Errorf("ASSERTION: J moved to row %d, want half a page", half)
	}
	sendKeys(t, term, "K")
	quickLookTopRow(t, term, "K did not come back", func(r int) bool { return r == 1 })

	// Past what the preview holds, so the first window is let go. 5000 rows are
	// about 1 MB. Each row stays beside its own number.
	presses := 5000 / (half - 1)
	sendKeys(t, term, strings.Repeat("J", presses))
	far := quickLookTopRow(t, term, "J did not read on past the first window", func(r int) bool { return r == 1+presses*(half-1) })
	copiesFrame(t, term, "quick-look-log-far")
	sendKeys(t, term, strings.Repeat("K", presses))
	quickLookTopRow(t, term, "K did not read back to the start", func(r int) bool { return r == 1 })
	t.Logf("%d presses reached row %d and came back", presses, far)

	// Inside: plain keys act on the file, and d does not reach the rail.
	sendKeys(t, term, tuitest.Tab)
	railLists(t, term, "tab did not go inside", []string{"Inside the file", "back to files"}, nil)
	// j moves the text's cursor, and the view stays while the cursor is in
	// it. d moves the view and the cursor together.
	sendKeys(t, term, "j")
	quickLookTopRow(t, term, "j inside scrolled the view", func(r int) bool { return r == 1 })
	sendKeys(t, term, "d")
	quickLookTopRow(t, term, "d inside did not move half a page", func(r int) bool { return r > 1 })
	if _, err := os.Stat(filepath.Join(dir, "zzlong.log")); err != nil {
		t.Errorf("ASSERTION: d inside the file reached the rail: %v", err)
	}
	railLists(t, term, "d inside opened something", []string{"Inside the file"}, []string{"Delete"})
	copiesFrame(t, term, "quick-look-log-inside")

	// The end of the file, with no line number it cannot know, and back.
	sendKeys(t, term, "G")
	railLists(t, term, "G did not show the end of the file", []string{fmt.Sprintf("row %d x", quickLookLogLines), "Line about"}, nil)
	copiesFrame(t, term, "quick-look-log-end")
	sendKeys(t, term, "g")
	quickLookTopRow(t, term, "g did not show the start of the file", func(r int) bool { return r == 1 })

	// Search: first in the held text, then on through the file. The match a
	// window read found comes with it, and N comes back.
	sendKeys(t, term, "/", "row 5000 x", tuitest.Enter)
	railLists(t, term, "the search did not find a row far down the file", []string{"row 5000 x", "n next"}, nil)
	// The query line shows the words as they are typed, so the search is
	// done when the match is lit, not when the words are on screen.
	if err := term.WaitFor(func(s tuitest.Screen) bool { return quickLookLitCells(s, "row 5000 x") > 0 }, uiTimeout); err != nil {
		t.Errorf("ASSERTION: the match on screen is not lit: %v", err)
	}
	copiesFrame(t, term, "quick-look-log-search")
	sendKeys(t, term, "n")
	railLists(t, term, "n past the last match did not say so", []string{"No more matches."}, nil)
	// N goes back past what is held, through the machine's backward search.
	sendKeys(t, term, "/", "row 7 x", tuitest.Enter)
	railLists(t, term, "a search with no match ahead did not say so", []string{"/ row 7 x", "No more matches."}, nil)
	sendKeys(t, term, "N")
	railLists(t, term, "N did not find the row far behind", []string{"row 7 x"}, []string{"No more matches."})
	sendKeys(t, term, "/", "NOT IN THE FILE", tuitest.Enter)
	railLists(t, term, "a search that finds nothing did not say so", []string{"No more matches."}, nil)
	sendKeys(t, term, tuitest.Esc)

	// Go to a line: the count gives an exact number, and the rows agree with it.
	sendKeys(t, term, tuitest.Tab, ":", "4321", tuitest.Enter)
	quickLookTopRow(t, term, "go to a line did not show that line", func(r int) bool { return r == 4321 })
	sendKeys(t, term, ":", "99999", tuitest.Enter)
	railLists(t, term, "a line past the end did not say how many there are", []string{"The file has 6000 lines."}, []string{"NOT IN THE FILE"})
	copiesFrame(t, term, "quick-look-log-goto")

	// Wrap: a row of the log takes more than one row of the panel.
	sendKeys(t, term, "g")
	quickLookTopRow(t, term, "g did not go back", func(r int) bool { return r == 1 })
	sendKeys(t, term, "w")
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		_, one, ok1 := findOnGrid(s, "row 1 x")
		_, two, ok2 := findOnGrid(s, "row 2 x")
		return ok1 && ok2 && two-one > 1
	}, uiTimeout); err != nil {
		t.Errorf("ASSERTION: w did not wrap the lines: %v\n%s", err, term.Snapshot())
	}
	copiesFrame(t, term, "quick-look-log-wrap")
	sendKeys(t, term, "w")

	// Back on the list: esc leaves the preview open, and j moves the list.
	sendKeys(t, term, tuitest.Esc)
	railLists(t, term, "esc did not come back to the list", []string{"go inside", "zzlong.log "}, []string{"Inside the file"})
	sendKeys(t, term, "k")
	railLists(t, term, "k on the list did not move to the file before it", []string{"zpage.pdf "}, []string{"go inside"})
	sendKeys(t, term, "j")
	railLists(t, term, "j on the list did not come back", []string{"zzlong.log ", "go inside"}, nil)

	// The wheel over the panel moves the file, with no key first.
	col, row, ok := findOnGrid(term.Screen(), "row 3 x")
	if !ok {
		t.Fatalf("no row 3:\n%s", term.Snapshot())
	}
	wheelAt(t, term, col, row, tuitest.MouseWheelDown, 2)
	quickLookTopRow(t, term, "the wheel did not move the file", func(r int) bool { return r == 7 })

	// f fills the area of the panes.
	titleRow := func(s tuitest.Screen) int { _, r, _ := findOnGrid(s, " zzlong.log "); return r }
	before := titleRow(term.Screen())
	sendKeys(t, term, "f")
	if err := term.WaitFor(func(s tuitest.Screen) bool { return titleRow(s) < before }, uiTimeout); err != nil {
		t.Errorf("ASSERTION: f did not make the panel taller: %v\n%s", err, term.Snapshot())
	}
	copiesFrame(t, term, "quick-look-log-full")
	sendKeys(t, term, "f")
	if err := term.WaitFor(func(s tuitest.Screen) bool { return titleRow(s) == before }, uiTimeout); err != nil {
		t.Errorf("ASSERTION: f did not put the panel back: %v\n%s", err, term.Snapshot())
	}
	alive(t, term, "after moving inside a file")
}

// TestQuickLookEndShowsALongLastLine goes to the end of wrapped texts. Where the
// last line alone wraps to more rows than the panel holds, the end shows that
// line's first rows, and j past the end and k back keep real rows on screen.
// Where the last lines are short, the end shows as many of them as fit.
//
// How this could pass wrongly: the start of a file shows rows too, so each end
// must hold the last line and not the first. And an end that showed only the
// last line would pass on the long one, so the short rows must show more than
// one line at the end.
func TestQuickLookEndShowsALongLastLine(t *testing.T) {
	term := quickLookWrapStart(t)

	// The short rows first, then the long line on a new open. w holds for the
	// rest of an open, and only closing it gives the next file its own default
	// (wrap, for a .txt), so the wrap-off half comes last.
	sendKeys(t, term, " ")
	railLists(t, term, "space did not show zzzmany.txt", []string{"zzzmany.txt ", "row 001"}, nil)
	sendKeys(t, term, tuitest.Tab)
	railLists(t, term, "tab did not go inside with wrap on", []string{"Inside the file", "cut lines"}, nil)
	sendKeys(t, term, "G")
	quickLookShows(t, term, "quick-look-wrap-rows-end", "G on short rows did not show the last rows",
		[]string{"row 080", "row 070"}, nil)

	sendKeys(t, term, tuitest.Esc)
	railLists(t, term, "esc did not come back to the list", []string{"go inside"}, []string{"Inside the file"})
	sendKeys(t, term, " ")
	railLists(t, term, "space did not close the preview", nil, []string{"row 080"})
	sendKeys(t, term, "k", " ")
	railLists(t, term, "space did not show zzwide.txt", []string{"zzwide.txt ", "alpha one"}, nil)
	sendKeys(t, term, tuitest.Tab)
	railLists(t, term, "tab did not go inside with wrap on", []string{"Inside the file", "cut lines"}, nil)

	// The last line is 4, its first characters W00000.
	sendKeys(t, term, "G")
	quickLookShows(t, term, "quick-look-wrap-long-end", "G did not show the long last line",
		[]string{"4  W00000"}, []string{"alpha one"})
	sendKeys(t, term, "j")
	railLists(t, term, "j past the end did not keep the long last line", []string{"4  W00000"}, []string{"alpha one"})
	// k waits for the picture to hold the line before the last, so it needs the
	// redraw bubbletea does after the j above, which moves nothing.
	sendKeys(t, term, "k")
	railLists(t, term, "k from the end did not show the line before the last", []string{"charlie three"}, []string{"bravo two"})

	// Wrap off: the four lines fit, the long one cut.
	cut := func(why string) {
		t.Helper()
		if err := term.WaitFor(func(s tuitest.Screen) bool {
			text := s.Text()
			for line := range strings.SplitSeq(text, "\n") {
				if _, after, ok := strings.Cut(line, "4  W00000"); ok && strings.Contains(after, "…") && strings.Contains(text, "alpha one") {
					return true
				}
			}
			return false
		}, uiTimeout); err != nil {
			t.Fatalf("ASSERTION: %s: want \"alpha one\" and line 4 cut on screen: %v\n%s", why, err, term.Snapshot())
		}
	}
	sendKeys(t, term, "w")
	cut("w did not cut the long line")
	sendKeys(t, term, "G")
	cut("G with the lines cut did not show the whole file")
	alive(t, term, "after the end of a long last line")
}

// quickLookOnHost waits for the stream after mark to hold want, then for the
// host to show one picture that place accepts, and returns it. A nil place
// accepts any. hostPictures replays the stream by the rules a real kitty keeps:
// see the ED 2 case there.
func quickLookOnHost(t *testing.T, term *tuitest.Terminal, out *lockedBuffer, mark int, want, why string, place func(shot.Image) bool) shot.Image {
	t.Helper()
	var pics []shot.Image
	if err := term.WaitFor(func(tuitest.Screen) bool {
		s := out.String()
		pics = hostPictures(t, []byte(s))
		return strings.Contains(s[mark:], want) && len(pics) == 1 && (place == nil || place(pics[0]))
	}, uiTimeout); err != nil {
		saveCockpitFrames(t, term, "quick-look-picture-missing", pics...)
		t.Fatalf("ASSERTION: %s: the host shows %d pictures %+v, want 1 in its place: %v\n%s", why, len(pics), pics, err, term.Snapshot())
	}
	return pics[0]
}

// TestRailQuickLookKittyPicture is the picture on a host with kitty graphics,
// which the test terminal says it has: the picture is uploaded and placed in
// the panel, at no more cells than its own pixels fill, and taken down when
// the preview closes. It stays through what happens to an open preview: a
// resize that leaves its box as it was, one that changes the box, a return to
// a size it was drawn at, a burst of resizes, and a panel opened over it. A walk
// past what tuios leaves on the host keeps that bounded, and the first picture
// still shows on the way back. See NEGATIVE_CONTROLS.md.
//
// How this could pass wrongly: a placement in the stream is not a picture on the
// host. The renderer's ED 2 drops the picture and its data, and tuios then sent
// only placements that the host refuses in silence. So the test reads the host
// through hostPictures, which drops them too, and it waits for an ED 2 where
// one is due, so the picture from before the resize cannot answer for the one
// after it.
//
// The wheel over the larger picture zooms in around the pointer, a drag pans
// it, and 0 and the keys + and - work the zoom. A zoom or a pan step places
// the picture again with a source rect: the test reads that rect in the host
// bytes, and checks that a drag sends no picture and takes none down.
//
// NEGATIVE CONTROL: with quickLookPlacement answering false, no placement is
// sent and the wait times out. With quickLookZoomWheel answering false, the
// test fails at "the wheel over tall.png did not show the zoom".
func TestRailQuickLookKittyPicture(t *testing.T) {
	out := &lockedBuffer{}
	term, _ := quickLookStart(t, "pic.png", nil, out)
	sendKeys(t, term, " ")
	railLists(t, term, "space did not show pic.png", []string{"pic.png ", "64 x 32"}, nil)
	const erase = hostClear
	resize := func(cols, rows int) int {
		t.Helper()
		mark := len(out.String())
		if err := term.Resize(cols, rows); err != nil {
			t.Fatalf("resize to %dx%d: %v", cols, rows, err)
		}
		return mark
	}
	var id string
	deadline := time.Now().Add(uiTimeout)
	for id == "" {
		for _, m := range kittyPlaceRe.FindAllStringSubmatch(out.String(), -1) {
			cols, _ := strconv.Atoi(m[2])
			rows, _ := strconv.Atoi(m[3])
			// 64 x 32 pixels: a few cells at any cell size, never the panel.
			if cols > 0 && cols <= 16 && rows > 0 && rows <= 8 {
				id = m[1]
			}
		}
		if id == "" && time.Now().After(deadline) {
			t.Fatalf("ASSERTION: no kitty placement of the picture at its own size was sent\n%s", term.Snapshot())
		}
		time.Sleep(50 * time.Millisecond)
	}

	// Its own pixels fill the same box at either width, and the panel moves.
	before := quickLookOnHost(t, term, out, 0, "", "pic.png before a resize", nil)
	// kitty with its cursor hidden shows a picture only after one more write, so
	// tuios sends an empty one. Real kitty's pixels are in NEGATIVE_CONTROLS.md.
	if err := term.WaitFor(func(tuitest.Screen) bool {
		s := out.String()
		place := strings.LastIndex(s, "a=p,")
		return place >= 0 && strings.Contains(s[place:], "\x1b[?2026l\x1b[?2026h\x1b[?2026l")
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: no empty write followed the picture, so kitty does not show it until the next input: %v", err)
	}
	mark := resize(160, 40)
	quickLookOnHost(t, term, out, mark, erase, "a wider terminal took pic.png off the host", func(p shot.Image) bool {
		return p.Cols == before.Cols && p.Rows == before.Rows && p.Col != before.Col
	})
	mark = resize(140, 40)
	quickLookOnHost(t, term, out, mark, erase, "a return to 140 columns took pic.png off the host", func(p shot.Image) bool {
		return p.Col == before.Col
	})

	if s := out.String()[mark:]; strings.Contains(s, "\x1b[2J") {
		t.Error("ASSERTION: a resize sent an ED 2 to a host with kitty graphics: that takes every picture off it")
	}

	// Another panel over the picture takes it down, and closing it puts it back.
	sendKeys(t, term, tuitest.Ctrl('p'))
	waitScreen(t, term, "the palette never opened over the preview", paletteTitle)
	if err := term.WaitFor(func(tuitest.Screen) bool { return len(hostPictures(t, []byte(out.String()))) == 0 }, uiTimeout); err != nil {
		t.Errorf("ASSERTION: the palette left the picture on top of it: %v", err)
	}
	mark = len(out.String())
	sendKeys(t, term, tuitest.Esc)
	quickLookOnHost(t, term, out, mark, "a=p,", "closing the palette did not bring pic.png back", nil)

	// Larger than the panel: its box follows the height, and an earlier size
	// comes back from what is already prepared.
	sendKeys(t, term, "j")
	railLists(t, term, "j did not move the preview to tall.png", []string{"tall.png ", "800 x 1100"}, nil)
	short := quickLookOnHost(t, term, out, 0, "", "tall.png", func(p shot.Image) bool { return p.Cols > 16 })
	mark = resize(140, 50)
	taller := quickLookOnHost(t, term, out, mark, erase, "a taller terminal took tall.png off the host", func(p shot.Image) bool {
		return p.Rows > short.Rows
	})
	saveCockpitFrames(t, term, "quick-look-kitty-taller", taller)
	mark = resize(140, 40)
	quickLookOnHost(t, term, out, mark, erase, "a return to 40 rows took tall.png off the host", func(p shot.Image) bool {
		return p.Rows == short.Rows
	})
	quickLookZoomSteps(t, term, out, short)

	// A drag of the window's edge: the picture waits for it to settle, and is
	// not sent to the host at every step.
	mark = len(out.String())
	const steps = 30
	for i := range steps {
		if err := term.Resize(142+2*i, 41+i%3); err != nil {
			t.Fatalf("resize step %d: %v", i, err)
		}
		time.Sleep(25 * time.Millisecond)
	}
	quickLookOnHost(t, term, out, mark, erase, "a burst of resizes took tall.png off the host", nil)
	if n := len(kittyPlaceRe.FindAllString(out.String()[mark:], -1)); n > steps/3 {
		t.Errorf("ASSERTION: %d resizes in a burst placed the picture %d times", steps, n)
	}
	_ = resize(140, 40)
	waitScreen(t, term, "the preview after the burst", "tall.png ", "800 x 1100")

	// A walk past what tuios leaves on the host. The host never holds more than
	// the bound, and pic.png, freed on the way, shows again on the way back.
	for i := range quickLookWalked {
		mark = len(out.String())
		sendKeys(t, term, "j")
		name := fmt.Sprintf("walk%02d.png", i)
		railLists(t, term, "j did not move the preview to "+name, []string{name + " "}, nil)
		quickLookOnHost(t, term, out, mark, "a=p,", name, nil)
	}
	if n := hostHeldPictures(out.String()); n > 8 {
		t.Errorf("ASSERTION: after the walk the host holds %d pictures, the bound is 8", n)
	}
	mark = len(out.String())
	sendKeys(t, term, "k")
	railLists(t, term, "k did not move the preview back", []string{fmt.Sprintf("walk%02d.png ", quickLookWalked-2)}, nil)
	for range quickLookWalked {
		sendKeys(t, term, "k")
	}
	railLists(t, term, "k did not move the preview to pic.png", []string{"pic.png ", "64 x 32"}, nil)
	quickLookOnHost(t, term, out, mark, "a=p,", "pic.png was not on the host on the way back", func(p shot.Image) bool {
		return p.Cols == before.Cols && p.Rows == before.Rows
	})

	// The report: a page of a PDF stays through a resize. It needs the reader.
	if _, err := exec.LookPath("pdftoppm"); err != nil {
		t.Log("no pdftoppm here: the PDF step is skipped")
	} else {
		for range quickLookWalked + 2 {
			sendKeys(t, term, "j")
		}
		railLists(t, term, "j did not move the preview to zpage.pdf", []string{"zpage.pdf ", "PDF"}, nil)
		page := quickLookOnHost(t, term, out, 0, "", "zpage.pdf", func(p shot.Image) bool { return p.Cols > 16 })
		mark = resize(160, 40)
		// The panel is centred on the screen and grows with it, so its left
		// edge can stay where it was. The page is placed again at the new
		// size, which moves it or widens it.
		wider := quickLookOnHost(t, term, out, mark, erase, "a wider terminal took the PDF page off the host", func(p shot.Image) bool {
			return p.Col != page.Col || p.Cols != page.Cols
		})
		saveCockpitFrames(t, term, "quick-look-kitty-pdf-resized", wider)
		mark = resize(140, 40)
		quickLookOnHost(t, term, out, mark, erase, "a return to 140 columns took the PDF page off the host", func(p shot.Image) bool {
			return p.Col == page.Col && p.Cols == page.Cols
		})
		// Zoomed past the pixels the page was read at, the long side of the
		// panes' area (140 by 40 cells of 8 by 16), the page is read again
		// sharper and placed with a source rect.
		//
		// The first zoom goes back to the fit at once, which stops its read,
		// and the same zoom again asks for a read of the same size. The
		// answer to the stopped read must not take the place of the new one.
		const readPx = 140 * 8
		pc, pr := page.Col+page.Cols/2, page.Row+page.Rows/2
		// TestQuickLookSharpReadAfterAReset holds the order where the stopped
		// read answers while the new one is out.
		mark = len(out.String())
		wheelAt(t, term, pc, pr, tuitest.MouseWheelUp, 8)
		sendKeys(t, term, "0")
		wheelAt(t, term, pc, pr, tuitest.MouseWheelUp, 8)
		var sharp quickLookCrop
		var w, h int
		if err := term.WaitFor(func(tuitest.Screen) bool {
			s := out.String()
			if sharp = lastQuickLookCrop(s[mark:]); !sharp.ok {
				return false
			}
			w, h = pictureSize([]byte(s), sharp.id)
			return max(w, h) > readPx*9/8
		}, uiTimeout); err != nil {
			t.Fatalf("ASSERTION: a zoom past the page's pixels did not place a sharper read: the last crop %+v is of a %dx%d picture: %v", sharp, w, h, err)
		}
		saveCockpitFrames(t, term, "quick-look-zoom-pdf", hostPictures(t, []byte(out.String()))...)
	}

	sendKeys(t, term, " ")
	if err := term.WaitFor(func(tuitest.Screen) bool {
		return len(hostPictures(t, []byte(out.String()))) == 0 && strings.Contains(out.String(), "\x1b_Ga=d,d=i,i=")
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: closing the preview did not take the picture down: %v", err)
	}
	alive(t, term, "after the kitty picture")
}

// kittyCropRe is a placement with a source rect: the picture's id, its cell
// box, and the rect x, y, w and h.
var kittyCropRe = regexp.MustCompile(`\x1b_Ga=p,i=(\d+),p=\d+,c=(\d+),r=(\d+),x=(\d+),y=(\d+),w=(\d+),h=(\d+),`)

// quickLookZoomLabel is the zoom in quick look's footer.
var quickLookZoomLabel = regexp.MustCompile(`zoom \d+%`)

// quickLookCrop is the last placement with a source rect in s.
type quickLookCrop struct {
	id         string
	x, y, w, h int
	ok         bool
}

func lastQuickLookCrop(s string) quickLookCrop {
	all := kittyCropRe.FindAllStringSubmatch(s, -1)
	if len(all) == 0 {
		return quickLookCrop{}
	}
	m := all[len(all)-1]
	n := func(i int) int { v, _ := strconv.Atoi(m[i]); return v }
	return quickLookCrop{id: m[1], x: n(4), y: n(5), w: n(6), h: n(7), ok: true}
}

// quickLookZoomSteps zooms and pans tall.png, shown at the fit in box fit, and
// leaves it at the fit again. The frames are quick-look-zoom-fit,
// quick-look-zoom-in and quick-look-zoom-drag.
func quickLookZoomSteps(t *testing.T, term *tuitest.Terminal, out *lockedBuffer, fit shot.Image) {
	t.Helper()
	saveCockpitFrames(t, term, "quick-look-zoom-fit", fit)
	cx, cy := fit.Col+fit.Cols/2, fit.Row+fit.Rows/2
	mark := len(out.String())
	// Five notches make the picture wider than the panel, so it is cut on
	// all four sides.
	wheelAt(t, term, cx, cy, tuitest.MouseWheelUp, 5)
	if err := term.WaitFor(func(s tuitest.Screen) bool { return quickLookZoomLabel.MatchString(s.Text()) }, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the wheel over tall.png did not show the zoom in the footer: %v\n%s", err, term.Snapshot())
	}
	// The zoom wants more pixels than the fit picture has, so a sharper copy
	// goes up once, and the placement moves to it.
	var crop quickLookCrop
	var pics []shot.Image
	if err := term.WaitFor(func(tuitest.Screen) bool {
		s := out.String()
		crop = lastQuickLookCrop(s[mark:])
		pics = hostPictures(t, []byte(s))
		return crop.ok && strings.Contains(s[mark:], "a=t,f=100,i="+crop.id+",") && len(pics) == 1 && pics[0].Cols > fit.Cols
	}, uiTimeout); err != nil {
		saveCockpitFrames(t, term, "quick-look-zoom-missing", pics...)
		t.Fatalf("ASSERTION: the wheel did not place a sharper copy of tall.png with a source rect: last %+v: %v\n%s", crop, err, term.Snapshot())
	}
	saveCockpitFrames(t, term, "quick-look-zoom-in", pics[0])
	pw, ph := pictureSize([]byte(out.String()), crop.id)
	if pw == 0 || crop.w >= pw || crop.h >= ph {
		t.Fatalf("ASSERTION: the zoomed source rect %+v is not a part of the %dx%d picture", crop, pw, ph)
	}
	// The wheel turned over the middle of the picture, so the middle stays.
	if mx, my := crop.x+crop.w/2, crop.y+crop.h/2; abs(mx-pw/2) > pw/20 || abs(my-ph/2) > ph/20 {
		t.Errorf("ASSERTION: the zoom moved the point under the pointer: the rect %+v has its middle at %d,%d, want about %d,%d", crop, mx, my, pw/2, ph/2)
	}

	// A drag to the left and up shows more of the right and the bottom.
	mark = len(out.String())
	const dx, dy = 8, 4
	mouseDrag(t, term, cx, cy, cx-dx, cy-dy, tuitest.MouseLeft, 0)
	var moved quickLookCrop
	if err := term.WaitFor(func(tuitest.Screen) bool {
		moved = lastQuickLookCrop(out.String()[mark:])
		return moved.ok && moved.id == crop.id && moved.x > crop.x && moved.y > crop.y
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the drag did not pan tall.png: before %+v, after %+v: %v", crop, moved, err)
	}
	pics = hostPictures(t, []byte(out.String()))
	if len(pics) != 1 {
		t.Fatalf("ASSERTION: after the drag the host shows %d pictures, want 1", len(pics))
	}
	saveCockpitFrames(t, term, "quick-look-zoom-drag", pics[0])
	s := out.String()[mark:]
	// h moves the view back to the left, with the keyboard inside the file.
	keyMark := len(out.String())
	sendKeys(t, term, "h")
	if err := term.WaitFor(func(tuitest.Screen) bool {
		c := lastQuickLookCrop(out.String()[keyMark:])
		return c.ok && c.x < moved.x && c.y == moved.y
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: h did not move the zoomed tall.png left from %+v: %v", moved, err)
	}
	if strings.Contains(s, "a=t,") {
		t.Error("ASSERTION: the drag sent a picture: a pan step must only place it again")
	}
	if strings.Contains(s, "a=d,d=i,i="+crop.id+",") {
		t.Error("ASSERTION: the drag took the placement down: a pan step replaces it")
	}
	// One motion report a cell: dx motion reports, each one placement at most.
	if n := len(kittyCropRe.FindAllString(s, -1)); n > dx {
		t.Errorf("ASSERTION: a drag of %d cells placed the picture %d times", dx, n)
	}

	// 0 fits the picture again, and + and - zoom in and back out.
	mark = len(out.String())
	sendKeys(t, term, "0")
	quickLookOnHost(t, term, out, mark, "a=p,", "0 did not fit tall.png", func(p shot.Image) bool {
		return p.Cols == fit.Cols && p.Rows == fit.Rows
	})
	sendKeys(t, term, "+")
	if err := term.WaitFor(func(s tuitest.Screen) bool { return quickLookZoomLabel.MatchString(s.Text()) }, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: + did not zoom in: %v\n%s", err, term.Snapshot())
	}
	mark = len(out.String())
	sendKeys(t, term, "-")
	if err := term.WaitFor(func(s tuitest.Screen) bool { return !quickLookZoomLabel.MatchString(s.Text()) }, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: - after + did not go back to the fit: %v\n%s", err, term.Snapshot())
	}
	quickLookOnHost(t, term, out, mark, "a=p,", "- did not fit tall.png", func(p shot.Image) bool {
		return p.Cols == fit.Cols && p.Rows == fit.Rows
	})

	// v shows the details. The zoom is of the file's own picture, so it ends
	// there: the keys move the details, and v back shows the picture at the
	// fit.
	sendKeys(t, term, "+")
	if err := term.WaitFor(func(s tuitest.Screen) bool { return quickLookZoomLabel.MatchString(s.Text()) }, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: + did not zoom in before v: %v\n%s", err, term.Snapshot())
	}
	sendKeys(t, term, "v")
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return strings.Contains(s.Text(), "Details") && !quickLookZoomLabel.MatchString(s.Text())
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the zoom stayed on after v showed another view: %v\n%s", err, term.Snapshot())
	}
	mark = len(out.String())
	sendKeys(t, term, "v")
	quickLookOnHost(t, term, out, mark, "a=p,", "v back to the picture did not show it at the fit", func(p shot.Image) bool {
		return p.Cols == fit.Cols && p.Rows == fit.Rows
	})
}

// quickLookWrapStart lists two texts in the rail, with the keyboard on the
// second: zzwide.txt, three short lines and a last line of about 20 KB, taller
// than the panel when it wraps, and zzzmany.txt, 80 short rows, more than the
// panel holds.
func quickLookWrapStart(t *testing.T) *tuitest.Terminal {
	t.Helper()
	term, dir := quickLookListed(t, []string{"TUIOS_KITTY_GRAPHICS=0"}, nil)
	var wide, many strings.Builder
	wide.WriteString("alpha one\nbravo two\ncharlie three\n")
	for i := 0; wide.Len() < 20<<10; i++ {
		fmt.Fprintf(&wide, "W%05d", i)
	}
	for i := range 80 {
		fmt.Fprintf(&many, "row %03d\n", i+1)
	}
	for name, body := range map[string]string{"zzwide.txt": wide.String() + "\n", "zzzmany.txt": many.String()} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	railLists(t, term, "the rail did not list the new texts", []string{"zzwide.txt", "zzzmany.txt"}, nil)
	quickLookFocusRail(t, term, "zzzmany.txt")
	return term
}

// quickLookPDFStart lists a PDF of six pages in the rail, with the keyboard on it.
func quickLookPDFStart(t *testing.T, env []string, out *lockedBuffer) (*tuitest.Terminal, string) {
	t.Helper()
	term, dir := quickLookListed(t, env, out)
	path := filepath.Join(dir, "zzbook.pdf")
	if err := os.WriteFile(path, pagedPDF(6), 0o600); err != nil {
		t.Fatal(err)
	}
	railLists(t, term, "the rail did not list the new PDF", []string{"zzbook.pdf"}, nil)
	quickLookFocusRail(t, term, "zzbook.pdf")
	return term, path
}

// quickLookPDFPage waits for a page of pagedPDF: its number in the panel, and its
// own colour in the picture on the host.
func quickLookPDFPage(t *testing.T, term *tuitest.Terminal, out *lockedBuffer, page, pages int, why string) {
	t.Helper()
	railLists(t, term, why, []string{fmt.Sprintf("Page %d of %d", page, pages)}, []string{"Reading"})
	var ink color.Color
	blue := uint32(page) * 0xffff / uint32(pages)
	if err := term.WaitFor(func(tuitest.Screen) bool {
		pics := hostPictures(t, []byte(out.String()))
		if len(pics) != 1 {
			return false
		}
		b := pics[0].Pixels.Bounds()
		ink = pics[0].Pixels.At(b.Min.X+b.Dx()/2, b.Min.Y+b.Dy()*7/10)
		_, _, got, _ := ink.RGBA()
		return max(got, blue)-min(got, blue) < 0x800
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: %s: the picture on the host is not page %d, its colour is %v: %v", why, page, ink, err)
	}
}

// TestQuickLookTurnsPDFPages moves through a PDF of six pages: J and K, the wheel,
// a click on the bar, then inside the file j and k, g and G, a held key, and : for a
// page. With the file emptied, the next page still shows from memory, and the page
// after it says what happened.
//
// How this could pass wrongly: the words "Page 2 of 6" come from the keys, and a
// picture could stay behind them. So each page has its own colour, and the test
// reads the colour from the picture on the host.
func TestQuickLookTurnsPDFPages(t *testing.T) {
	if _, err := exec.LookPath("pdftoppm"); err != nil {
		t.Skip("no pdftoppm here")
	}
	out := &lockedBuffer{}
	term, path := quickLookPDFStart(t, nil, out)
	shows := func(page int, why string) { quickLookPDFPage(t, term, out, page, 6, why) }

	sendKeys(t, term, " ")
	railLists(t, term, "space did not show the PDF", []string{"zzbook.pdf ", "PDF", "J K page", "tab go inside"}, nil)
	shows(1, "the first page")
	sendKeys(t, term, "J")
	shows(2, "J did not turn the page")
	saveCockpitFrames(t, term, "quick-look-pdf-page", hostPictures(t, []byte(out.String()))...)
	sendKeys(t, term, "K")
	shows(1, "K did not turn the page back")
	col, row, ok := findOnGrid(term.Screen(), "zzbook.pdf ")
	if !ok {
		t.Fatalf("no panel:\n%s", term.Snapshot())
	}
	// The wheel over the picture zooms, so the wheel that turns the page is
	// over the line that names the file, under the title.
	wheelAt(t, term, col+20, row+1, tuitest.MouseWheelDown, 1)
	shows(2, "the wheel did not turn the page")
	wheelAt(t, term, col+20, row+1, tuitest.MouseWheelUp, 1)
	shows(1, "the wheel did not turn the page back")

	// A click on the bar goes to the page under it, and the preview stays open.
	col, row, ok = findOnGrid(term.Screen(), "Page 1  ")
	if !ok {
		t.Fatalf("no bar:\n%s", term.Snapshot())
	}
	mouseClick(t, term, col+50, row, tuitest.MouseLeft, 0)
	railLists(t, term, "a click on the bar did not turn the page", []string{"zzbook.pdf "}, []string{"Page 1 of 6"})

	// Inside: plain keys turn pages, and : goes to one.
	sendKeys(t, term, tuitest.Tab, "G")
	shows(6, "G did not go to the last page")
	sendKeys(t, term, "j")
	shows(6, "j went past the last page")
	sendKeys(t, term, "g")
	shows(1, "g did not go to the first page")
	sendKeys(t, term, "j", "j", "j", "j")
	shows(5, "a held key did not end on its page")
	sendKeys(t, term, ":", "4", tuitest.Enter)
	shows(4, ": did not go to the page")
	sendKeys(t, term, ":", "99", tuitest.Enter)
	railLists(t, term, "a page past the end did not say how many there are", []string{"The file has 6 pages.", "Page 4 of 6"}, nil)
	saveCockpitFrames(t, term, "quick-look-pdf-past-end", hostPictures(t, []byte(out.String()))...)

	// The page next to the one shown is read ahead, so it shows with the file empty.
	// Closing lets go of the pages, so only the one read ahead now is held.
	sendKeys(t, term, " ")
	railLists(t, term, "space did not close the preview", nil, []string{"Page 4 of 6"})
	sendKeys(t, term, " ")
	shows(1, "the preview did not open on the first page again")
	time.Sleep(2 * time.Second) // nothing on the screen says the read ahead ended
	// Empty, not removed: a removed file takes its row and the preview with it.
	if err := os.Truncate(path, 0); err != nil {
		t.Fatal(err)
	}
	sendKeys(t, term, "J")
	shows(2, "the next page was not held in memory")
	sendKeys(t, term, "J")
	railLists(t, term, "a page that cannot be read did not say why", []string{"Page 3 of 6", "tuios could not draw this page."}, []string{"Reading"})
	sendKeys(t, term, "K")
	shows(2, "a page that cannot be read stopped the keys")

	// A read that fails before any tool runs is still a page, and K still works.
	if os.Geteuid() != 0 {
		if err := os.Chmod(path, 0); err != nil {
			t.Fatal(err)
		}
		sendKeys(t, term, "J", "J", "J")
		railLists(t, term, "a file with no read permission did not say so", []string{"Page 5 of 6", "no permission"}, []string{"Reading"})
		sendKeys(t, term, "K")
		railLists(t, term, "a failed read stopped the keys", []string{"Page 4 of 6"}, []string{"Page 5 of 6", "Reading"})
	}
	alive(t, term, "after turning pages")
}

// TestQuickLookPDFWordsAt16Colours is a PDF on a host that cannot draw the picture:
// the panel shows the words of the page, and J turns to the next page's words.
func TestQuickLookPDFWordsAt16Colours(t *testing.T) {
	for _, tool := range []string{"pdftotext", "pdfinfo"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("no " + tool + " here")
		}
	}
	term, _ := quickLookPDFStart(t, []string{"TUIOS_KITTY_GRAPHICS=0", "TERM=xterm", "COLORTERM="}, nil)
	sendKeys(t, term, " ")
	railLists(t, term, "the words of the first page did not show", []string{"Page 1 of 6", "words of leaf 1"}, []string{"cannot draw"})
	sendKeys(t, term, "J")
	railLists(t, term, "J did not show the words of the next page", []string{"Page 2 of 6", "words of leaf 2"}, []string{"words of leaf 1", "Reading"})
	saveCockpitFrames(t, term, "quick-look-pdf-words-16")
}

// quickLookFilmSeconds is the length of quickLookFilmStart's film.
const quickLookFilmSeconds = 20

// quickLookFilmStart lists a film in the rail, with the keyboard on it. Its colour
// follows the time, so a test can tell which frame it was sent, and every frame is a
// key frame, so the frame is the one asked for.
func quickLookFilmStart(t *testing.T, env []string, out *lockedBuffer) *tuitest.Terminal {
	t.Helper()
	term, dir := quickLookListed(t, env, out)
	quickLookMakeFilm(t, filepath.Join(dir, "zzfilm.mp4"))
	railLists(t, term, "the rail did not list the new film", []string{"zzfilm.mp4"}, nil)
	quickLookFocusRail(t, term, "zzfilm.mp4")
	return term
}

// quickLookMakeFilm writes the film. See quickLookFilmStart.
func quickLookMakeFilm(t *testing.T, path string) {
	t.Helper()
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg here")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("no ffprobe here")
	}
	src := fmt.Sprintf("color=c=black:s=320x180:r=5:d=%d,format=yuv444p,geq=lum='60':cb='255':cr='107+128*T/%d'", quickLookFilmSeconds, quickLookFilmSeconds)
	if b, err := exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", src, "-g", "1", "-pix_fmt", "yuv420p", path).CombinedOutput(); err != nil {
		t.Fatalf("make a test film: %v\n%s", err, b)
	}
}

// quickLookFilmPicture is the main frame on the host: the largest picture.
func quickLookFilmPicture(pics []shot.Image) (shot.Image, bool) {
	var best shot.Image
	for _, p := range pics {
		if p.Cols*p.Rows > best.Cols*best.Rows {
			best = p
		}
	}
	return best, best.Pixels != nil
}

// quickLookFilmAt waits for a position: the clock in the bar, and the frame of that
// second on the host.
func quickLookFilmAt(t *testing.T, term *tuitest.Terminal, out *lockedBuffer, seconds int, why string) {
	t.Helper()
	railLists(t, term, why, []string{fmt.Sprintf("0:%02d  ", seconds)}, []string{"Reading"})
	want := 107 + 128*float64(seconds)/quickLookFilmSeconds
	var got float64
	if err := term.WaitFor(func(tuitest.Screen) bool {
		p, ok := quickLookFilmPicture(hostPictures(t, []byte(out.String())))
		if !ok {
			return false
		}
		b := p.Pixels.Bounds()
		r, _, _, _ := p.Pixels.At(b.Min.X+b.Dx()/2, b.Min.Y+b.Dy()/2).RGBA()
		// The red channel rises with Cr, so the frame says its own time.
		got = float64(r >> 8)
		return got >= 0 && quickLookFilmSecond(got) >= float64(seconds)-0.7 && quickLookFilmSecond(got) <= float64(seconds)+1.7
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: %s: the frame on the host is from %.1f s, want %d s (Cr %.0f): %v", why, quickLookFilmSecond(got), seconds, want, err)
	}
}

// quickLookFilmSecond turns a frame's red channel into its time: Y 60, Cb 255, and Cr
// from 107 to 235 over the film, through BT.601. Video range stops Cr at 240.
func quickLookFilmSecond(red float64) float64 {
	cr := (red-(60-16)*1.164)/1.596 + 128
	return (cr - 107) * quickLookFilmSeconds / 128
}

// TestQuickLookMovesInAFilm moves through a film: J and K, the wheel, a click and a
// drag on the bar, then inside the file j and k, h and l, g and G. t shows seven small
// frames, and t hides them. A clip with one key frame shows a frame too.
//
// How this could pass wrongly: the clock comes from the keys, and an old frame could
// stay behind it. So the frame's colour says its own time, and the test reads it from
// the picture on the host.
func TestQuickLookMovesInAFilm(t *testing.T) {
	out := &lockedBuffer{}
	term := quickLookFilmStart(t, nil, out)
	at := func(seconds int, why string) { quickLookFilmAt(t, term, out, seconds, why) }

	sendKeys(t, term, " ")
	railLists(t, term, "space did not show the film", []string{"zzfilm.mp4 ", "Film", "320 x 180", "J K skip 5%", "t filmstrip", "0:20"}, nil)
	at(1, "the first frame is 5 percent in")
	sendKeys(t, term, "J")
	at(2, "J did not skip 5 percent")
	saveCockpitFrames(t, term, "quick-look-film", hostPictures(t, []byte(out.String()))...)
	sendKeys(t, term, "K")
	at(1, "K did not skip back")

	col, row, ok := findOnGrid(term.Screen(), "zzfilm.mp4 ")
	if !ok {
		t.Fatalf("no panel:\n%s", term.Snapshot())
	}
	// Over the line that names the file: over the frame the wheel zooms.
	wheelAt(t, term, col+20, row+1, tuitest.MouseWheelDown, 5)
	at(2, "the wheel did not move 1 percent a turn")
	wheelAt(t, term, col+20, row+1, tuitest.MouseWheelUp, 5)
	at(1, "the wheel did not move back")

	// A click on the bar, then a drag. The drag goes on outside the track.
	col, row, ok = findOnGrid(term.Screen(), "0:01  ")
	if !ok {
		t.Fatalf("no bar:\n%s", term.Snapshot())
	}
	mousePress(t, term, col+40, row, tuitest.MouseLeft, 0)
	railLists(t, term, "a press on the bar did not seek", []string{"zzfilm.mp4 "}, []string{"0:01  ", "Reading"})
	clock := regexp.MustCompile(`\d:\d\d  `)
	pressed := clock.FindString(term.Snapshot())
	mouseMotion(t, term, col+70, row, tuitest.MouseLeft, 0)
	railLists(t, term, "a drag on the bar did not seek", []string{"zzfilm.mp4 "}, []string{pressed, "Reading"})
	held := clock.FindString(term.Snapshot())
	mouseRelease(t, term, col+70, row, tuitest.MouseLeft, 0)
	// A later drag that did not start on the bar leaves the position alone.
	mousePress(t, term, col+10, row-5, tuitest.MouseLeft, 0)
	mouseMotion(t, term, col+20, row-5, tuitest.MouseLeft, 0)
	mouseRelease(t, term, col+20, row-5, tuitest.MouseLeft, 0)
	time.Sleep(300 * time.Millisecond)
	railLists(t, term, "a drag after the release went on seeking", []string{"zzfilm.mp4 ", held}, []string{"Reading"})

	// Inside: plain keys move in seconds.
	sendKeys(t, term, tuitest.Tab, "g")
	railLists(t, term, "tab did not go inside", []string{"Inside the file", "j k 1 second"}, nil)
	at(0, "g did not go to the start")
	sendKeys(t, term, "j")
	at(1, "j did not move 1 second")
	sendKeys(t, term, "l")
	at(2, "l did not move 1 second")
	sendKeys(t, term, "h")
	at(1, "h did not move back")
	sendKeys(t, term, "k")
	at(0, "k did not move back")
	sendKeys(t, term, "G")
	at(19, "G did not go to the end")

	// The filmstrip: seven small frames, across the film, and they go when asked.
	sendKeys(t, term, "t")
	var pics []shot.Image
	if err := term.WaitFor(func(tuitest.Screen) bool {
		pics = hostPictures(t, []byte(out.String()))
		return len(pics) == quickLookStripOnHost
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: t did not show the filmstrip: the host shows %d pictures, want %d: %v", len(pics), quickLookStripOnHost, err)
	}
	seen := map[int]int{}
	for _, p := range pics {
		if p.Rows < 10 {
			seen[p.Row]++
		}
	}
	if len(seen) != 1 {
		t.Errorf("ASSERTION: the small frames are not on one row: %v", seen)
	}
	saveCockpitFrames(t, term, "quick-look-film-strip", pics...)
	sendKeys(t, term, "t")
	if err := term.WaitFor(func(tuitest.Screen) bool { return len(hostPictures(t, []byte(out.String()))) == 1 }, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: t did not hide the filmstrip: %v", err)
	}
	sendKeys(t, term, " ")
	if err := term.WaitFor(func(tuitest.Screen) bool { return len(hostPictures(t, []byte(out.String()))) == 0 }, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: closing the preview did not take the frames down: %v", err)
	}
	alive(t, term, "after moving in a film")
}

// quickLookStripOnHost is the main frame and the seven small ones.
const quickLookStripOnHost = 8

// TestQuickLookFilmAtEachDepth is a film on hosts with no kitty graphics. At 256
// colours the frame and the filmstrip are block glyphs. At 16 colours there is no
// frame: the panel says the film's facts, and the keys still move the position.
func TestQuickLookFilmAtEachDepth(t *testing.T) {
	t.Run("256", func(t *testing.T) {
		term := quickLookFilmStart(t, []string{"TUIOS_KITTY_GRAPHICS=0", "TERM=xterm-256color", "COLORTERM="}, nil)
		sendKeys(t, term, " ")
		railLists(t, term, "the film did not show", []string{"zzfilm.mp4 ", "0:01  "}, []string{"cannot draw"})
		sendKeys(t, term, "J", "t")
		railLists(t, term, "J did not move", []string{"0:02  "}, []string{"Reading"})
		time.Sleep(3 * time.Second) // nothing on the screen says the filmstrip ended
		saveCockpitFrames(t, term, "quick-look-film-256")
	})
	t.Run("16", func(t *testing.T) {
		term := quickLookFilmStart(t, []string{"TUIOS_KITTY_GRAPHICS=0", "TERM=xterm", "COLORTERM="}, nil)
		sendKeys(t, term, " ")
		railLists(t, term, "the film's facts did not show", []string{"This terminal cannot draw the frame.", "H.264, 320 x 180, 5 frames each second. Audio: none.", "0:01  "}, []string{"filmstrip"})
		sendKeys(t, term, "J")
		railLists(t, term, "J did not move the position", []string{"0:02  "}, []string{"0:01  ", "Reading"})
		saveCockpitFrames(t, term, "quick-look-film-16")
	})
}

// quickLookSpinGIF is a GIF of n frames, each a flat colour of its own.
func quickLookSpinGIF(t *testing.T, n int) []byte {
	t.Helper()
	all := &gif.GIF{}
	for i := range n {
		pal := color.Palette{color.RGBA{uint8(i * 255 / (n - 1)), 0, 255, 255}}
		f := image.NewPaletted(image.Rect(0, 0, 200, 100), pal)
		all.Image, all.Delay = append(all.Image, f), append(all.Delay, 10)
	}
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, all); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// TestQuickLookShowsEachKindOfFile walks the kinds of file that have a view of their
// own: JSON laid out, a CSV table with columns that move, an archive of each type, a
// binary file in hex, and the frames of a GIF.
//
// How this could pass wrongly: a table could be the raw text with the same words in
// it. So the test looks for a cell lined up under its header, which raw text has not.
func TestQuickLookShowsEachKindOfFile(t *testing.T) {
	out := &lockedBuffer{}
	term, dir := quickLookListed(t, nil, out)
	var tgz bytes.Buffer
	gz := gzip.NewWriter(&tgz)
	tw := tar.NewWriter(gz)
	for _, name := range []string{"app/bin/tuios", "app/docs/guide.md", "app/LICENSE"} {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: 5}); err != nil {
			t.Fatal(err)
		}
		_, _ = tw.Write([]byte("hello"))
	}
	_ = tw.Close()
	_ = gz.Close()
	var zipped bytes.Buffer
	zw := zip.NewWriter(&zipped)
	w, _ := zw.Create("inside/zipped.txt")
	_, _ = w.Write([]byte("hello"))
	_ = zw.Close()
	var csvText strings.Builder
	csvText.WriteString("id,name,region,score,joined,team,site,note,extra,last\n")
	for i := range 60 {
		fmt.Fprintf(&csvText, "%d,person %d,eu-west,%d.5,2026-01-01,the long team name,the long site name,a long enough note here,and more,tail%d\n", 1000+i, i, i, i)
	}
	blob := make([]byte, 40000)
	for i := range blob {
		blob[i] = byte(i)
	}
	for name, data := range map[string][]byte{
		"aconfig.json": []byte(`{"name":"tuios","list":[1,2],"deep":{"key":"value"}}`),
		"bdata.csv":    []byte(csvText.String()),
		"cpack.tar.gz": tgz.Bytes(),
		"dpack.zip":    zipped.Bytes(),
		"eblob.dat":    blob,
		"fspin.gif":    quickLookSpinGIF(t, 5),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	railLists(t, term, "the rail did not list the new files", []string{"fspin.gif"}, nil)
	open := func(name string) {
		t.Helper()
		quickLookFocusRail(t, term, name)
		sendKeys(t, term, " ")
	}
	shut := func() {
		t.Helper()
		sendKeys(t, term, tuitest.Esc)
		railLists(t, term, "esc did not close the preview", nil, []string{"other files"})
		sendKeys(t, term, tuitest.Esc)
	}

	open("aconfig.json")
	railLists(t, term, "the JSON was not laid out", []string{`"name": "tuios",`, `"key": "value"`, "Laid out for reading."}, []string{`{"name"`})
	copiesFrame(t, term, "quick-look-json")
	shut()

	open("bdata.csv")
	railLists(t, term, "the CSV is not a table", []string{"CSV", "60 rows", "10 columns", "Columns 1 to"}, []string{"id,name"})
	hc, _, hok := findOnGrid(term.Screen(), "region")
	cc, _, cok := findOnGrid(term.Screen(), "eu-west")
	if !hok || !cok || hc != cc {
		t.Errorf("ASSERTION: the column is not lined up: region at %d, its cell at %d\n%s", hc, cc, term.Snapshot())
	}
	// A number ends where its header ends.
	sc, _, sok := findOnGrid(term.Screen(), "score")
	nc, _, nok := findOnGrid(term.Screen(), "0.5")
	if !sok || !nok || sc+5 != nc+3 {
		t.Errorf("ASSERTION: the numbers are not right aligned: score at %d, 0.5 at %d", sc, nc)
	}
	saveCockpitFrames(t, term, "quick-look-csv")
	sendKeys(t, term, tuitest.Tab, "l", "l")
	railLists(t, term, "l did not move a column", []string{"Columns 3 to", "region"}, []string{"person 3 "})
	sendKeys(t, term, "v")
	railLists(t, term, "v did not show the text", []string{"Text", "id,name,region"}, nil)
	sendKeys(t, term, "v")
	railLists(t, term, "v did not show the details", []string{"Permissions", "rw-------"}, nil)
	sendKeys(t, term, "v")
	railLists(t, term, "v did not come back to the table", []string{"Columns 3 to"}, []string{"Permissions"})
	sendKeys(t, term, tuitest.Tab)
	shut()

	open("cpack.tar.gz")
	railLists(t, term, "the tar.gz is not listed", []string{"Archive", "3 items", "app/", "bin/", "tuios", "guide.md", "5 B"}, nil)
	saveCockpitFrames(t, term, "quick-look-archive")
	shut()
	open("dpack.zip")
	railLists(t, term, "the zip is not listed", []string{"Archive", "1 item", "inside/", "zipped.txt"}, nil)
	shut()

	open("eblob.dat")
	railLists(t, term, "the binary file is not in hex", []string{"00000000  00 01 02 03", "Showing the first 16 KiB."}, nil)
	sendKeys(t, term, "J", "J", "J")
	railLists(t, term, "J did not move in the hex", []string{"eblob.dat "}, []string{"00000000  00 01"})
	saveCockpitFrames(t, term, "quick-look-hex")
	shut()

	open("fspin.gif")
	railLists(t, term, "the GIF has no frames", []string{"Frame 1 of 5", "J K frame"}, nil)
	red := func(frame int, why string) {
		t.Helper()
		railLists(t, term, why, []string{fmt.Sprintf("Frame %d of 5", frame)}, []string{"Reading"})
		want := uint32(frame-1) * 255 / 4
		var got uint32
		if err := term.WaitFor(func(tuitest.Screen) bool {
			pics := hostPictures(t, []byte(out.String()))
			if len(pics) != 1 {
				return false
			}
			b := pics[0].Pixels.Bounds()
			r, _, _, _ := pics[0].Pixels.At(b.Min.X+b.Dx()/2, b.Min.Y+b.Dy()/2).RGBA()
			got = r >> 8
			return max(got, want)-min(got, want) < 6
		}, uiTimeout); err != nil {
			t.Fatalf("ASSERTION: %s: the frame's red is %d, want %d: %v", why, got, want, err)
		}
	}
	red(1, "the first frame")
	sendKeys(t, term, "J", "J")
	red(3, "J did not step the frames")
	saveCockpitFrames(t, term, "quick-look-gif", hostPictures(t, []byte(out.String()))...)
	sendKeys(t, term, "K")
	red(2, "K did not step back")
	alive(t, term, "after each kind of file")
}

// TestQuickLookShowsADiff is a changed file in a git folder: v shows the diff and then
// the details, and comes back to the text. A file with no changes has no diff.
func TestQuickLookShowsADiff(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git here")
	}
	term, dir := quickLookListed(t, nil, nil)
	for _, args := range [][]string{{"init", "-q"}, {"add", "main.go", "notes.md"}, {"-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-qm", "one"}} {
		if b, err := exec.Command(git, append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, b)
		}
	}
	src, err := os.ReadFile(filepath.Join(dir, "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(string(src), "// main says hello.", "// main says hello to the world.", 1)
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(changed), 0o600); err != nil {
		t.Fatal(err)
	}
	quickLookFocusRail(t, term, "main.go")
	sendKeys(t, term, " ")
	railLists(t, term, "the file did not show", []string{"package main"}, nil)
	sendKeys(t, term, "v")
	railLists(t, term, "v did not show the diff", []string{" Diff ", "Details", "-// main says hello.", "+// main says hello to the world."}, []string{"package main\n"})
	saveCockpitFrames(t, term, "quick-look-diff")
	sendKeys(t, term, "v")
	railLists(t, term, "v did not show the details", []string{"Permissions", "rw-r--r--", "changed on", "not staged"}, nil)
	saveCockpitFrames(t, term, "quick-look-details")
	sendKeys(t, term, "v")
	railLists(t, term, "v did not come back to the text", []string{"package main"}, []string{"Permissions"})
	sendKeys(t, term, "j")
	railLists(t, term, "the notes did not show", []string{"Quick look notes"}, nil)
	sendKeys(t, term, "v")
	railLists(t, term, "a file with no changes", []string{"Permissions", "no changes on"}, []string{" Diff "})
	alive(t, term, "after the views")
}

// TestQuickLookReadsRichMarkdown reads a document with HTML, alerts, footnotes, a
// reference link, a closed section and a Mermaid diagram.
//
// How this could pass wrongly: the words would be there as raw source too. So the test
// also checks that no tag, no marker and no fence reaches the panel.
//
// The diagram is a flowchart. On this host, which has kitty graphics, it is
// a picture under a header that offers the source and the switch to text. A
// click on "text" draws it through the block renderer the agents thread
// shares: its two nodes are on the panel. A stand-in sketch plugin is installed and
// answers with fakeCells, which spell PLUGIN-DREW, for a type tuios does not
// draw itself; a flowchart never reaches it.
func TestQuickLookReadsRichMarkdown(t *testing.T) {
	host := &lockedBuffer{}
	term, dir, base := quickLookListedBase(t, nil, host)
	plug := t.TempDir()
	if err := os.MkdirAll(filepath.Join(plug, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest, err := os.ReadFile(filepath.Join("..", "..", "plugins", "sketch", "tuios-plugin.toml"))
	if err != nil {
		t.Fatal(err)
	}
	writeFiles(t, plug, map[string]string{"tuios-plugin.toml": string(manifest)})
	if err := os.WriteFile(filepath.Join(plug, "bin", "sketch"), []byte("#!/bin/sh\ncat >/dev/null\necho '"+fakeCells+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	// The folder holds its program, so the build step does not run: it
	// builds from the sketch module of the repository, which a copy lacks.
	if out, err := tuiosCLI(t, base, "plugins", "install", plug, "--yes", "--no-build"); err != nil {
		t.Fatalf("install the plugin: %v\n%s", err, out)
	}
	// The install writes config.toml, and the reload puts the rail back as the
	// file has it, so the rail is opened again.
	waitFor(t, term, "the reload to hide the rail", func(s tuitest.Screen) bool {
		_, _, ok := findOnGrid(s, "main.go")
		return !ok
	})
	toggleSidebarViaPalette(t, term)
	waitForAll(t, term, uiTimeout, "the listing after the install", "main.go", "notes.md")
	doc := `<!-- a hidden comment -->
<h2 align="center">Rich title</h2>

<script>alert("hidden script")</script>

Some <b>bold</b> words, a <kbd>key</kbd>, and a [link][site].

> [!WARNING]
> Mind the step.

A claim[^one] here.

<details>
<summary>More words</summary>

The secret body.
</details>

![a logo](logo.png)

` + "```mermaid\nflowchart LR\n  A[Start] --> B[Stop]\n```" + `

[site]: https://example.com
[^one]: The note text.
`
	if err := os.WriteFile(filepath.Join(dir, "zrich.md"), []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	railLists(t, term, "the rail did not list the document", []string{"zrich.md"}, nil)
	quickLookFocusRail(t, term, "zrich.md")
	sendKeys(t, term, " ")
	railLists(t, term, "the document did not read as Markdown",
		[]string{"Rich title", "bold", "Warning", "Mind the step.", "[1]", "1. The note text.", "More words", "Image: a logo", "picture / text", "show the source"},
		[]string{"<h2", "<b>", "</", "[!WARNING]", "[^one]", "[site]", "hidden", "The secret body.", "```", "flowchart", "-->", "PLUGIN-DREW", "Start", "Stop"})
	// On a host with kitty graphics the diagram is a picture on the rows
	// under its header. A click on "text" in the header draws it as text, as
	// in the thread.
	row := rowWith(term.Screen(), "picture / text")
	waitPlaced(t, term, host, func(p hostPlace) bool { return p.row == row+1 && p.rows > 0 })
	saveCockpitFrames(t, term, "quick-look-rich-markdown", hostPictures(t, []byte(host.String()))...)
	col := strings.Index(term.Screen().Line(row), "text   show the source")
	mouseClick(t, term, len([]rune(term.Screen().Line(row)[:col]))+1, row, tuitest.MouseLeft, 0)
	railLists(t, term, "ASSERTION: a click on text draws the diagram as text", []string{"Start", "Stop", "picture / text"}, []string{"flowchart"})
	saveCockpitFrames(t, term, "quick-look-rich-markdown-text")
	pause(t, "a click, not a double click", time.Second)
	// A click on the diagram's header shows its source, as in the thread.
	row = rowWith(term.Screen(), "show the source")
	if row < 0 {
		t.Fatalf("ASSERTION: the diagram has no header that offers its source\n%s", term.Snapshot())
	}
	col = strings.Index(term.Screen().Line(row), "show the source")
	mouseClick(t, term, len([]rune(term.Screen().Line(row)[:col]))+1, row, tuitest.MouseLeft, 0)
	railLists(t, term, "ASSERTION: a click on the header shows the source", []string{"flowchart LR", "show the diagram"}, nil)
	sendKeys(t, term, tuitest.Tab, tuitest.Enter)
	railLists(t, term, "enter did not open the section", []string{"The secret body."}, nil)
	alive(t, term, "after rich Markdown")
}

// Kitty commands for the pictures the previews send: an upload, a free (the
// uppercase delete, which drops the image data) and an unplace (the lowercase
// one, which keeps it).
var (
	kittyUploadRe = regexp.MustCompile(`\x1b_Ga=t,(?:[^;,]*,)*?i=(\d+)[,;]`)
	kittyFreeRe   = regexp.MustCompile(`\x1b_Ga=d,d=I,i=(\d+)[,;]`)
)

// previewIDs is every id in the stream matched by re, within the range of
// ids tuios gives its preview pictures, in order of first use, with the
// number of times each was matched.
func previewIDs(re *regexp.Regexp, stream string) ([]uint64, map[uint64]int) {
	var order []uint64
	n := map[uint64]int{}
	for _, m := range re.FindAllStringSubmatch(stream, -1) {
		id, err := strconv.ParseUint(m[1], 10, 32)
		if err != nil || id < 0xF200_0000 || id >= 0xF300_0000 {
			continue
		}
		if n[id] == 0 {
			order = append(order, id)
		}
		n[id]++
	}
	return order, n
}

// TestQuickLookFreesThePicturesItLeaves walks quick look through a folder of
// 80 pictures on a host with kitty graphics. Each picture is uploaded once,
// and the previewer keeps 64. A picture it forgets must be freed on the host
// too, or every picture ever shown stays in the terminal's image memory, up
// to the terminal's own quota, which the panes' images share. The picture on
// screen must stay, and a picture is freed once.
//
// NEGATIVE CONTROL: see NEGATIVE_CONTROLS.md. A build that keeps every
// uploaded id fails with 80 pictures live.
func TestQuickLookFreesThePicturesItLeaves(t *testing.T) {
	const pictures, kept = 80, 64
	out := &lockedBuffer{}
	term, dir := quickLookListed(t, nil, out)
	// '-' sorts before 'i': the pictures list between notes.md and pic.png.
	for i := range pictures {
		img := image.NewRGBA(image.Rect(0, 0, 24, 12))
		c := color.RGBA{uint8(i * 3), uint8(255 - i*3), uint8(i * 7), 255}
		for y := range 12 {
			for x := range 24 {
				img.Set(x, y, c)
			}
		}
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("p-%02d.png", i)), b.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	waitForAll(t, term, uiTimeout, "the pictures in the listing", "p-00.png")
	quickLookFocusRail(t, term, "p-00.png")

	// One row at a time, each step waiting for the new picture's placement.
	shown := make([]uint64, 0, pictures)
	off := 0
	for i := range pictures {
		if i == 0 {
			sendKeys(t, term, " ")
		} else {
			sendKeys(t, term, "j")
		}
		deadline := time.Now().Add(uiTimeout)
		for len(shown) == i {
			s := out.String()
			for _, loc := range kittyPlaceRe.FindAllStringSubmatchIndex(s[off:], -1) {
				id, err := strconv.ParseUint(s[off+loc[2]:off+loc[3]], 10, 32)
				if err != nil || id < 0xF200_0000 || id >= 0xF300_0000 || slices.Contains(shown, id) {
					continue
				}
				shown = append(shown, id)
				off += loc[1]
				break
			}
			if len(shown) == i {
				if time.Now().After(deadline) {
					t.Fatalf("no placement of a new picture at p-%02d.png\n%s", i, term.Snapshot())
				}
				time.Sleep(50 * time.Millisecond)
			}
		}
	}
	railLists(t, term, "the walk did not end on p-79.png", []string{"p-79.png", "24 x 12"}, []string{"64 x 32"})

	// The frees for the last pictures forgotten go out with the frame that
	// shows the next picture; give that frame a moment to land.
	var stream string
	var sent, freed []uint64
	var frees map[uint64]int
	deadline := time.Now().Add(2 * time.Second)
	for {
		stream = out.String()
		sent, _ = previewIDs(kittyUploadRe, stream)
		freed, frees = previewIDs(kittyFreeRe, stream)
		if len(sent)-len(freed) <= kept || time.Now().After(deadline) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	live := len(sent) - len(freed)

	art := artifactDir(t)
	report := fmt.Sprintf("uploaded %d: %v\nfreed %d: %v\nlive %d\n", len(sent), sent, len(freed), freed, live)
	if err := os.WriteFile(filepath.Join(art, "preview-ids.txt"), []byte(report), 0o644); err != nil {
		t.Errorf("save the ids: %v", err)
	}
	t.Logf("after %d pictures: %d uploaded, %d freed, %d live", pictures, len(sent), len(freed), live)

	if live > kept {
		t.Errorf("ASSERTION: %d pictures are still in the terminal after quick look showed %d, want at most %d", live, pictures, kept)
	}

	// The picture on screen is not freed, and its last placement stands.
	cur := strconv.FormatUint(shown[len(shown)-1], 10)
	place := strings.LastIndex(stream, "\x1b_Ga=p,i="+cur+",")
	unplace := strings.LastIndex(stream, "\x1b_Ga=d,d=i,i="+cur+",")
	switch {
	case frees[shown[len(shown)-1]] > 0:
		t.Errorf("ASSERTION: the picture on screen (id %s) was freed", cur)
	case place < 0 || unplace > place:
		t.Errorf("ASSERTION: the picture on screen (id %s) is not placed: last placement at %d, last unplace at %d", cur, place, unplace)
	default:
		t.Logf("the picture on screen (id %s) is placed and not freed", cur)
	}

	// Each freed picture is freed once.
	again := 0
	for _, id := range freed {
		if frees[id] > 1 {
			again++
			t.Errorf("ASSERTION: picture %d was freed %d times", id, frees[id])
		}
	}
	if again == 0 {
		t.Logf("no picture was freed more than once (%d freed)", len(freed))
	}
	alive(t, term, "after the walk")
}

// hostHeldPictures is how many pictures a host holds after stream, placed or
// not, by the rules hostPictures keeps.
func hostHeldPictures(stream string) int {
	held := map[uint32]bool{}
	for _, m := range placedAPC.FindAllStringSubmatch(stream, -1) {
		if m[0] == "\x1b[2J" {
			clear(held)
			continue
		}
		p := kittyParams(m[3])
		switch {
		case p["a"] == "t" || p["a"] == "T":
			held[atoiU32(p["i"])] = true
		case p["a"] == "d" && p["d"] == "I":
			delete(held, atoiU32(p["i"]))
		}
	}
	return len(held)
}

// clickNoteGone waits out the note a ctrl+click on a file row leaves: the
// click copies the row's path. The frames start clean, and a note seen after
// that comes from the key under test, not from the click.
func clickNoteGone(t *testing.T, term *tuitest.Terminal) {
	t.Helper()
	if err := term.WaitForText("Copied the path.", uiTimeout); err != nil {
		t.Fatalf("the click on a file row did not copy its path: %v\n%s", err, term.Snapshot())
	}
	railLists(t, term, "the note of the click stayed", nil, []string{"Copied the path."})
}

// quadrantCells counts the quadrant glyphs on screen (U+2596..U+259F).
func quadrantCells(s tuitest.Screen) int {
	n := 0
	cols, rows := s.Size()
	for y := range rows {
		for x := range cols {
			if r := s.Cell(x, y).Rune; r >= 0x2596 && r <= 0x259f {
				n++
			}
		}
	}
	return n
}

// pictureColours counts the colours of the block glyph cells on screen.
func pictureColours(s tuitest.Screen) int {
	seen := map[tuitest.Color]bool{}
	cols, rows := s.Size()
	for y := range rows {
		for x := range cols {
			c := s.Cell(x, y)
			if c.Rune >= 0x2580 && c.Rune <= 0x259f || c.Rune >= 0x1fb00 && c.Rune <= 0x1fbff {
				seen[c.Fg], seen[c.Bg] = true, true
			}
		}
	}
	return len(seen)
}

// TestRailFilesOpenOnDemand is #1385: a layout that leaves files out keeps the
// section hidden by default, and the footer control and file search open it. It
// lands where the default layout puts it, after terminals and above agents. The
// footer control is the person's switch, so it saves the layout with files and
// later without. File search shows the section for the moment, with a close
// control, and leaves the layout as it is. The controls are in
// NEGATIVE_CONTROLS.md.
func TestRailFilesOpenOnDemand(t *testing.T) {
	const layout = "sessions:25,terminals,agents:34"
	dir := fileViewFixture(t)
	if err := os.WriteFile(filepath.Join(dir, "alpha", "needle.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	// More files than the share holds, so the listing ends in a count.
	for i := range 30 {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("extra%02d.txt", i)), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cfg := strings.Replace(railConfig(28), "[appearance.sidebar]\n",
		"[appearance.sidebar]\nsections = \""+layout+"\"\n", 1)
	term, base := railClient(t, "e2e", cfg, startOpts{cols: 120, rows: 40})
	// An agent pane for the agents section, and plain panes for the terminals
	// section, because the rail lists an agent pane only under agents. Seven plain
	// panes make terminals compete with files for lines, which is when the share
	// shows.
	renameWindow(t, term, "WAITING")
	if out, err := tuiosCLI(t, base, "set-agent-state", "needs_input", "-s", "e2e", "-w", "WAITING"); err != nil {
		t.Fatalf("set-agent-state: %v\n%s", err, out)
	}
	for range 7 {
		newWindow(t, term)
	}
	renameWindow(t, term, "SHELL")
	enterTerminalMode(t, term)
	runInShell(t, term, "cd "+dir+" && printf '\\033]7;file://%s\\033\\\\%s\\n' \"$PWD\" lis\"\"ted", "listed", uiTimeout)
	leaveTerminalMode(t, term)

	// The section is shut, and the footer control is the only "files" on the rail.
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return railRowOf(s, "agents") >= 0 && railRowOf(s, "alpha/") < 0
	}, uiTimeout); err != nil {
		t.Fatalf("the rail never settled with files shut: %v\n%s", err, term.Snapshot())
	}
	railShot(t, term, "files-shut")

	clickFiles := func() {
		t.Helper()
		col, row, ok := findFooterFiles(term.Screen())
		if !ok {
			t.Fatalf("the rail drew no files control:\n%s", term.Snapshot())
		}
		mouseClick(t, term, col+1, row, tuitest.MouseLeft, 0)
	}
	placed := func(s tuitest.Screen) bool {
		terminals, listing, agents := railRowOf(s, "terminals"), railRowOf(s, "alpha/"), railRowOf(s, "agents")
		return terminals >= 0 && terminals < listing && listing < agents
	}
	// The header is left out: a section the switch opened carries a close
	// control there, which a section the layout names does not, and the path
	// beside it is cut to the room that leaves. Both are checked on their own
	// below.
	railText := func(s tuitest.Screen) string {
		_, rows := s.Size()
		header := filesHeaderRow(s)
		var b strings.Builder
		for r := range rows {
			if r != header {
				b.WriteString(railLine(s, r))
			}
			b.WriteByte('\n')
		}
		return b.String()
	}

	clickFiles()
	if err := term.WaitFor(placed, uiTimeout); err != nil {
		railShot(t, term, "files-click-failed")
		t.Fatalf("a click on files did not open the section between terminals and agents: %v\n%s", err, term.Snapshot())
	}
	railShot(t, term, "files-open")
	const withFiles = "sessions:25,terminals,files:25,agents:34"
	// The switch saves config.toml, as the section editor does. The file is
	// read and not get-config: the set-config calls below make a session
	// override, which get-config reports first.
	sectionsAre := func(want, why string) {
		t.Helper()
		waitFileHas(t, configPathIn(base), why, uiTimeout, func(s string) bool {
			for line := range strings.SplitSeq(s, "\n") {
				if k, v, ok := strings.Cut(line, "="); ok && strings.TrimSpace(k) == "sections" {
					return strings.Trim(strings.TrimSpace(v), "'\"") == want
				}
			}
			return false
		})
	}
	sectionsAre(withFiles, "the click on files did not save the layout with files")

	// On a rail short enough that the sections compete for lines, the opened
	// section draws what the same section draws when the layout names it. That
	// holds its place and its share to the default layout.
	if err := term.Resize(120, 20); err != nil {
		t.Fatalf("resize: %v", err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		_, rows := s.Size()
		return rows == 20 && placed(s)
	}, uiTimeout); err != nil {
		t.Fatalf("the short rail lost the section's place: %v\n%s", err, term.Snapshot())
	}
	opened := railText(term.Screen())
	if filesHeaderClose(term.Screen()) >= 0 {
		t.Errorf("the section the switch saved offers a close control:\n%s", term.Snapshot())
	}
	railShot(t, term, "files-open-short")
	setLayout := func(sections string) {
		t.Helper()
		if out, err := tuiosCLI(t, base, "set-config", "appearance.sidebar.sections", sections, "-s", "e2e"); err != nil {
			t.Fatalf("set-config %s: %v\n%s", sections, err, out)
		}
	}
	// A layout that looks different first, so the match below is a new frame and
	// not the frame already on screen.
	setLayout("sessions:25,agents:34")
	if err := term.WaitFor(func(s tuitest.Screen) bool { return railRowOf(s, "terminals") < 0 }, uiTimeout); err != nil {
		t.Fatalf("the rail never took the layout with no terminals: %v\n%s", err, term.Snapshot())
	}
	setLayout(withFiles)
	if err := term.WaitFor(func(s tuitest.Screen) bool { return railText(s) == opened }, uiTimeout); err != nil {
		t.Fatalf("the opened section differs from a section the layout names: %v\nopened:\n%s\nnamed:\n%s", err, opened, railText(term.Screen()))
	}
	if filesHeaderClose(term.Screen()) >= 0 {
		t.Errorf("a section the layout names offers a close control:\n%s", term.Snapshot())
	}
	if err := term.Resize(120, 40); err != nil {
		t.Fatalf("resize: %v", err)
	}
	// extra05 only fits on the tall rail, so the footer below is read from the
	// frame drawn at this height.
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return placed(s) && railRowOf(s, "extra05") >= 0
	}, uiTimeout); err != nil {
		t.Fatalf("the section left its place after the layout came back: %v\n%s", err, term.Snapshot())
	}

	clickFiles()
	if err := term.WaitFor(func(s tuitest.Screen) bool { return railRowOf(s, "alpha/") < 0 }, uiTimeout); err != nil {
		t.Fatalf("a second click did not hide the section: %v\n%s", err, term.Snapshot())
	}
	sectionsAre(layout, "the second click did not save the layout without files")

	// The rail's file search reaches the section the same way. Ctrl+B f is
	// the Files view's, so the search starts from the rail: s focuses it in
	// window mode, and ctrl+f is the rail's search.
	enterTerminalMode(t, term)
	leaveTerminalMode(t, term)
	if err := term.SendKeys("s", tuitest.Ctrl('f')); err != nil {
		t.Fatal(err)
	}
	if err := term.WaitForText("Search files", uiTimeout); err != nil {
		t.Fatalf("file search did not open: %v\n%s", err, term.Snapshot())
	}
	if err := term.SendKeys("needle.txt"); err != nil {
		t.Fatal(err)
	}
	if err := term.WaitForText("alpha/needle.txt", uiTimeout); err != nil {
		t.Fatalf("file search did not find the file: %v\n%s", err, term.Snapshot())
	}
	if err := term.SendKeys(tuitest.Enter); err != nil {
		t.Fatal(err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return railRowOf(s, "needle.txt") > railRowOf(s, "terminals") && !strings.Contains(s.Text(), "Search files")
	}, uiTimeout); err != nil {
		t.Fatalf("file search did not open the section: %v\n%s", err, term.Snapshot())
	}
	railShot(t, term, "files-search")
	if filesHeaderClose(term.Screen()) < 0 {
		t.Errorf("the section file search opened has no close control:\n%s", term.Snapshot())
	}
	sectionsAre(layout, "file search changed the saved layout")
	if err := term.SendKeys(tuitest.Esc); err != nil {
		t.Fatal(err)
	}

	// With no terminals in the layout, the section goes after sessions.
	if out, err := tuiosCLI(t, base, "set-config", "appearance.sidebar.sections", "sessions:25,agents:34", "-s", "e2e"); err != nil {
		t.Fatalf("set-config: %v\n%s", err, out)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		sessions, listing, agents := railRowOf(s, "sessions"), railRowOf(s, "needle.txt"), railRowOf(s, "agents")
		return railRowOf(s, "terminals") < 0 && sessions >= 0 && sessions < listing && listing < agents
	}, uiTimeout); err != nil {
		t.Fatalf("the section did not go after sessions: %v\n%s", err, term.Snapshot())
	}
	railShot(t, term, "files-no-terminals")
	alive(t, term, "after opening the files section on demand")
}

// quickLookWrapOpen writes name into its own listing of the quick look fixture,
// opens it with space and goes inside with tab. It returns the file's lines.
//
// zzwrap.txt wraps when it opens. Its line 1 is wide characters, 2 cells each.
// Its line 2 is a Latin letter with a halfwidth sound mark, one cell to the
// panel, sixty times, then ASCII to 200 cells. Its line 3 is ASCII alone. Lines
// 4 to 102 are short, so the gutter takes 3 digits.
//
// zzwrap.go does not wrap when it opens. Its line 2 wraps at least twice with w,
// and its return is on a later row.
func quickLookWrapOpen(t *testing.T, name string) (*tuitest.Terminal, []string) {
	t.Helper()
	var text strings.Builder
	// 321 characters, 642 cells: at the code column of 81 cells that is 8 rows
	// by cells, but 9 rows of whole characters, 40 to a row.
	text.WriteString(strings.Repeat("〇一二三四五六七八九", 32))
	text.WriteString("〇\n")
	text.WriteString(strings.Repeat("qﾟ", 60))
	for i := range 35 {
		fmt.Fprintf(&text, "k%03d", i)
	}
	text.WriteString("\n")
	for i := range 50 {
		fmt.Fprintf(&text, "a%03d", i)
	}
	text.WriteString("\n")
	for i := 4; i <= 102; i++ {
		fmt.Fprintf(&text, "end %d\n", i)
	}
	files := map[string]string{
		"zzwrap.txt": text.String(),
		"zzwrap.go": "func f() int { return 1 }\n" +
			`func g() string { s := "` + strings.Repeat("x", 150) + `"; return s }` + "\n" +
			"func h() {}\nfunc k() {}\nfunc m() {}\n",
	}
	term, dir := quickLookListed(t, []string{"TUIOS_KITTY_GRAPHICS=0"}, nil)
	if err := os.WriteFile(filepath.Join(dir, name), []byte(files[name]), 0o600); err != nil {
		t.Fatal(err)
	}
	railLists(t, term, "the rail did not list "+name, []string{name}, nil)
	quickLookFocusRail(t, term, name)
	sendKeys(t, term, " ")
	railLists(t, term, "space did not show "+name, []string{name + " ", "go inside"}, nil)
	sendKeys(t, term, tuitest.Tab)
	railLists(t, term, "tab did not go inside "+name, []string{"Inside the file"}, nil)
	return term, strings.Split(strings.TrimSuffix(files[name], "\n"), "\n")
}

// quickLookLineRows returns the code cells of line n's rows in the quick look
// panel: the screen rows from the row whose gutter shows n to the row before the
// next numbered row, each cut to the code column. It is nil until line n and
// the number after it are on screen.
func quickLookLineRows(s tuitest.Screen, n int) [][]tuitest.Cell {
	cols, rows := s.Size()
	num := strconv.Itoa(n) + "  "
	for r := range rows {
		for b := range cols {
			// The panel's left frame, blanks, the number and two blanks.
			if s.Cell(b, r).Content != "│" {
				continue
			}
			d := b + 1
			for d < cols && s.Cell(d, r).Content == " " {
				d++
			}
			if d == b+1 || !gridMatchesAt(s, d, r, num) {
				continue
			}
			x := d + len(num)
			// The code column ends two cells before the right frame: a blank
			// and the scroll bar's column sit between them.
			top := r
			for top > 0 && s.Cell(b, top).Content != "╭" {
				top--
			}
			right := b + 1
			for right < cols && s.Cell(right, top).Content != "╮" {
				right++
			}
			var out [][]tuitest.Cell
			for k := r; k < rows && s.Cell(b, k).Content == "│"; k++ {
				if c := s.Cell(x-3, k).Content; k > r && c >= "0" && c <= "9" {
					return out
				}
				row := make([]tuitest.Cell, 0, right-2-x)
				for c := x; c < right-2; c++ {
					row = append(row, s.Cell(c, k))
				}
				out = append(out, row)
			}
			return nil
		}
	}
	return nil
}

// TestQuickLookWrapsWideCharactersWhole wraps a line of wide characters. Each
// row holds whole characters, so every character is on a row once, and no row
// ends in the ellipsis of a cut line. With wrap off the line is cut, and then
// it does end in one.
//
// How this could pass wrongly: a row that lost a character at its edge still
// shows a full row, so the test reads every character of the line in order.
func TestQuickLookWrapsWideCharactersWhole(t *testing.T) {
	term, lines := quickLookWrapOpen(t, "zzwrap.txt")
	if err := term.WaitFor(func(s tuitest.Screen) bool { return quickLookLineRows(s, 3) != nil }, uiTimeout); err != nil {
		t.Fatalf("lines 1 to 3 are not on screen: %v\n%s", err, term.Snapshot())
	}
	copiesFrame(t, term, "quick-look-wrap-wide")

	want := []rune(lines[0])
	var shown []string
	var counts, ellipses []int
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		shown, counts, ellipses = nil, nil, nil
		for i, row := range quickLookLineRows(s, 1) {
			n, last := 0, ""
			for _, c := range row {
				if c.Width != 0 && c.Content != " " {
					shown = append(shown, c.Content)
					n, last = n+1, c.Content
				}
			}
			counts = append(counts, n)
			if last == "…" {
				ellipses = append(ellipses, i)
			}
		}
		if len(counts) == 0 || len(ellipses) > 0 || strings.Join(shown, "") != lines[0] {
			return false
		}
		// Every row but the last is full: the same count of wide characters,
		// as many as the code column holds. A row cut short holds fewer.
		for _, n := range counts[:len(counts)-1] {
			if n != counts[0] {
				return false
			}
		}
		return true
	}, uiTimeout); err != nil {
		var missing []int
		j := 0
		for i, r := range want {
			for j < len(shown) && shown[j] == "…" {
				j++
			}
			if j < len(shown) && shown[j] == string(r) {
				j++
			} else {
				missing = append(missing, i)
			}
		}
		t.Errorf("ASSERTION: line 1 does not wrap whole: %d rows holding %v characters, rows %v end in \"…\", characters %v of %d are on no row: %v\n%s",
			len(counts), counts, ellipses, missing, len(want), err, term.Snapshot())
	}

	// Wrap off: the line is cut at the edge, and the lines after it show.
	sendKeys(t, term, "w")
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		rows := quickLookLineRows(s, 1)
		return len(rows) == 1 && len(rows[0]) > 0 && rows[0][len(rows[0])-1].Content == "…" && strings.Contains(s.Text(), "end 4")
	}, uiTimeout); err != nil {
		t.Errorf("ASSERTION: w did not cut line 1 to one row ending in \"…\" with \"end 4\" on screen: %v\n%s", err, term.Snapshot())
	}
}

// TestQuickLookWrapsSoundMarksWhole wraps a line of Latin letters, each with a
// halfwidth sound mark, then ASCII. Every ASCII character of the line is on a
// row in order, no row ends in the ellipsis of a cut line, and no row is empty.
// The ASCII line after it wraps whole too, which shows the rows are read right.
func TestQuickLookWrapsSoundMarksWhole(t *testing.T) {
	term, lines := quickLookWrapOpen(t, "zzwrap.txt")
	if err := term.WaitFor(func(s tuitest.Screen) bool { return quickLookLineRows(s, 3) != nil }, uiTimeout); err != nil {
		t.Fatalf("lines 1 to 3 are not on screen: %v\n%s", err, term.Snapshot())
	}
	copiesFrame(t, term, "quick-look-wrap-marks")

	var want strings.Builder
	for _, r := range lines[1] {
		if r < 0x80 {
			want.WriteRune(r)
		}
	}
	var got strings.Builder
	var ellipses, empty, short []int
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		got.Reset()
		ellipses, empty, short = nil, nil, nil
		rows := quickLookLineRows(s, 2)
		for i, row := range rows {
			last := ""
			for _, c := range row {
				if c.Width != 0 && c.Content != " " {
					last = c.Content
					for _, r := range c.Content {
						if r < 0x80 {
							got.WriteRune(r)
						}
					}
				}
			}
			switch {
			case last == "":
				empty = append(empty, i)
			case last == "…":
				ellipses = append(ellipses, i)
			}
			// Row 0 is the sixty letters with their marks and 21 ASCII, 81
			// cells; row 1 is 81 ASCII. Each fills the code column to its
			// last cell.
			if i < len(rows)-1 && len(row) > 0 && strings.TrimSpace(row[len(row)-1].Content) == "" {
				short = append(short, i)
			}
		}
		return len(rows) > 0 && got.String() == want.String() && len(ellipses)+len(empty)+len(short) == 0
	}, uiTimeout); err != nil {
		t.Errorf("ASSERTION: line 2 does not wrap whole: its rows hold %d of its %d ASCII characters (%q), rows %v end in \"…\", rows %v are empty, rows %v stop before the last cell: %v\n%s",
			got.Len(), want.Len(), got.String(), ellipses, empty, short, err, term.Snapshot())
	}

	// The ASCII line wraps whole.
	var line3 string
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		var b strings.Builder
		for _, row := range quickLookLineRows(s, 3) {
			for _, c := range row {
				if c.Width != 0 && c.Content != " " {
					b.WriteString(c.Content)
				}
			}
		}
		line3 = b.String()
		return line3 == lines[2]
	}, uiTimeout); err != nil {
		t.Errorf("ASSERTION: line 3's rows hold %q, want %q: %v\n%s", line3, lines[2], err, term.Snapshot())
	}
}

// TestQuickLookWrapKeepsColours wraps a Go line whose return is on its third
// row. That return keeps the keyword's colour, the same as the return of line 1.
//
// How this could pass wrongly: two plain cells have the same colour too, so the
// keyword's colour must differ from the plain identifier s's.
func TestQuickLookWrapKeepsColours(t *testing.T) {
	term, _ := quickLookWrapOpen(t, "zzwrap.go")
	// at is the cells of word on the rows, after the rows before from: its row
	// and its first cell, or -1.
	at := func(rows [][]tuitest.Cell, from int, word string) (int, int) {
		for i := from; i < len(rows); i++ {
			for c := 0; c+len(word) <= len(rows[i]); c++ {
				var b strings.Builder
				for _, cell := range rows[i][c : c+len(word)] {
					b.WriteString(cell.Content)
				}
				if b.String() == word {
					return i, c
				}
			}
		}
		return -1, -1
	}
	// The highlight is there before w: line 1's return is not drawn plain.
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		one, two := quickLookLineRows(s, 1), quickLookLineRows(s, 2)
		kr, kc := at(one, 0, "return")
		sr, sc := at(two, 0, "s :=")
		return kr >= 0 && sr >= 0 && one[kr][kc].Fg != two[sr][sc].Fg
	}, uiTimeout); err != nil {
		t.Fatalf("line 1's return is not highlighted: %v\n%s", err, term.Snapshot())
	}

	sendKeys(t, term, "w")
	var one, two [][]tuitest.Cell
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		one, two = quickLookLineRows(s, 1), quickLookLineRows(s, 2)
		r, _ := at(two, 1, "return")
		return len(two) >= 3 && r >= 1
	}, uiTimeout); err != nil {
		t.Fatalf("w did not wrap line 2 with its return on a later row: %v\n%s", err, term.Snapshot())
	}
	copiesFrame(t, term, "quick-look-wrap-colours")

	kr, kc := at(one, 0, "return")
	sr, sc := at(two, 0, "s :=")
	rr, rc := at(two, 1, "return")
	if kr < 0 || sr < 0 {
		t.Fatalf("line 1's return or line 2's s is not on screen:\n%s", term.Snapshot())
	}
	keyword, plain := one[kr][kc].Fg, two[sr][sc].Fg
	if keyword == plain {
		t.Errorf("ASSERTION: line 1's return and the identifier s are the same colour %+v: the code is not highlighted", keyword)
	}
	for i, c := range two[rr][rc : rc+len("return")] {
		if c.Fg != keyword {
			t.Errorf("ASSERTION: cell %d of the return on row %d of line 2 is %+v, want the keyword's %+v (the identifier s is %+v)\n%s", i, rr, c.Fg, keyword, plain, term.Snapshot())
		}
	}
}

// TestQuickLookCopyModeSelectsAndCopies goes inside a text preview, presses [
// for copy mode, and copies with the keys copy mode has over a pane: w v e y
// copies a word, and V j y copies a line the panel wraps over two rows as one
// line, with no newline where the row breaks. q and esc go back to the
// preview's own keys.
func TestQuickLookCopyModeSelectsAndCopies(t *testing.T) {
	long := strings.Repeat("abcdefghij", 12)
	text := "alpha beta gamma\nsecond line here\n" + long + "\nafter\n"
	out := &lockedBuffer{}
	term, dir := quickLookListed(t, []string{"TUIOS_KITTY_GRAPHICS=0"}, out)
	if err := os.WriteFile(filepath.Join(dir, "zzcopy.txt"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	railLists(t, term, "the rail did not list zzcopy.txt", []string{"zzcopy.txt"}, nil)
	quickLookFocusRail(t, term, "zzcopy.txt")
	sendKeys(t, term, " ")
	railLists(t, term, "space did not show zzcopy.txt", []string{"zzcopy.txt ", "go inside"}, nil)
	sendKeys(t, term, tuitest.Tab)
	railLists(t, term, "tab did not go inside", []string{"Inside the file", "select"}, nil)

	enter := func(why string) {
		t.Helper()
		sendKeys(t, term, "[")
		railLists(t, term, why, []string{"yank", "visual"}, nil)
	}
	enter("[ did not start copy mode in the preview")
	sendKeys(t, term, "w", "v", "e")
	time.Sleep(200 * time.Millisecond)
	saveArtifact(t, term, artifactDir(t), "quicklook-copy-select")
	from := len(clipboardWrites(out))
	sendKeys(t, term, "y")
	if got := rawWrite(t, term, out, from, "w v e y"); got != "beta" {
		t.Fatalf("w v e y copied %q, want %q", got, "beta")
	}
	// A yank keeps copy mode, as over a pane, and q leaves it.
	sendKeys(t, term, "q")
	railLists(t, term, "q did not end copy mode", []string{"Inside the file", "select"}, nil)

	enter("[ did not start copy mode again")
	from = len(clipboardWrites(out))
	sendKeys(t, term, "j", "j", "V", "j", "y")
	if got := strings.TrimRight(rawWrite(t, term, out, from, "j j V j y"), "\n"); got != long {
		t.Fatalf("V over the two rows of a wrapped line copied %q, want the line whole: %q", got, long)
	}

	sendKeys(t, term, tuitest.Esc)
	railLists(t, term, "esc did not end copy mode", []string{"Inside the file", "select"}, nil)
	alive(t, term, "after copy mode in the preview")
}
