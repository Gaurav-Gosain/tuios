package tuie2e

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

func TestAdvancedTours(t *testing.T) {
	b, p := tuitest.Ctrl('b'), tuitest.Ctrl('p')
	type action struct {
		title string
		keys  []any
	}
	for _, tc := range []struct {
		id    string
		steps []action
		end   string
	}{
		{"tiling", []action{
			{"Split right", []any{b, "|"}},
			{"Change the width", []any{b, "t", "<"}},
			{"Swap places", []any{b, "t", "H"}},
			{"Split down", []any{b, "-"}},
			{"Zoom a pane", []any{b, "z"}},
		}, "See all panes"},
		{"floating", []action{
			{"Float this pane", []any{b, "t", "f"}},
			{"Make room to move", []any{b, "t", "<"}},
			{"Move the pane", []any{"drag"}},
			{"Pin a view", []any{p, "Picture in picture", tuitest.Enter}},
			{"Tile this pane", []any{b, "t", "f"}},
		}, "Open the scratch pane"},
		{"layouts", []action{
			{"Master and stack", []any{p, "Layout: master-stack", tuitest.Enter}},
			{"Change the master", []any{tuitest.Enter}},
			{"Scroll across panes", []any{p, "Layout: scrolling", tuitest.Enter}},
			{"Size a column", []any{b, "L", "6"}},
			{"Return to splits", []any{p, "Layout: BSP tiling", tuitest.Enter}},
		}, "Balance the splits"},
		{"selection", []action{
			{"Read the output", []any{b, "["}},
			{"Select a line", []any{"V"}},
			{"Extend the selection", []any{"k", tuitest.Enter}},
			{"Clear the selection", []any{"q"}},
			{"Select a block", []any{tuitest.Ctrl('v')}},
		}, "Choose the columns"},
		{"sidebar", []action{
			{"Find the sidebar", []any{b, "b", b, "b"}},
			{"Focus the sidebar", []any{b, "e"}},
			{"Sessions and panes", []any{tuitest.Enter}},
			{"Move between rows", []any{"j", "j"}},
			{"Open a row menu", []any{"g", "j", "m"}},
		}, "Resize the sidebar"},
		{"folders", []action{
			{"Show hidden files", []any{"."}},
			{"Restore the list", []any{"."}},
			{"Choose two folders", []any{"\\"}},
			{"Change one folder", []any{tuitest.Enter}},
			{"Compare the lists", []any{tuitest.Tab}},
		}, "Adjust the divider"},
		{"previews", []action{
			{"Open Files", []any{b, "f"}},
			{"Read Markdown", []any{" "}},
			{"Open two sides", []any{"\\"}},
		}, "Switch sides"},
		{"transfers", []action{
			{"Choose the destination", []any{"\\"}},
			{"Return to the source", []any{tuitest.Tab}},
			{"Choose files", []any{tuitest.Enter}},
			{"Check progress", []any{b, "u"}},
		}, "Resume a copy"},
		{"navigate", []action{
			{"Search everywhere", []any{b, "G"}},
			{"Limit the list", []any{b, "W"}},
			{"Visit another workspace", []any{b, "w", "2", b, "w", "1"}},
		}, "Return to a pane"},
		{"tasks", []action{
			{"Open the agents page", []any{b, "i"}},
			{"See the tasks", []any{"b"}},
		}, "Change the layout"},
		{"commands", []action{
			{"Open the palette", []any{p}},
			{"Find the help", []any{p, "Show help", tuitest.Enter}},
			{"Open the pane menu", []any{"\x1b[21;2~"}},
		}, "See the next key"},
		{"appearance", []action{
			{"Browse settings", []any{b, ","}},
			{"Find a setting", []any{p, "Settings: gap", tuitest.Enter}},
			{"Inspect the keys", []any{b, "k"}},
			{"Preview a theme", []any{p, "Theme picker", tuitest.Enter}},
		}, "Choose a look"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			base, dir := t.TempDir(), t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "example.md"), []byte("# Example\n"), 0600); err != nil {
				t.Fatal(err)
			}
			writeConfig(t, base, "[startup]\ndaemon = true\ntiled = true\nlayout = \"bsp\"\n[appearance]\nmotion = \"none\"\n")
			term := startIn(t, base, startOpts{cols: 120, rows: 34, daemonDefault: true, dir: dir})
			waitBoot(t, term)
			newWindow(t, term)
			if tc.id == "tasks" {
				mustCLI(t, base, "set-agent-state", "working", "-w", "0", "--harness", "claude-code")
				waitUntil(t, "the board tour is available", uiTimeout, func() (bool, string) {
					list, _ := tuiosCLI(t, base, "tour")
					return strings.Contains(list, "tasks "), list
				})
			}
			mustCLI(t, base, "tour", tc.id)
			for _, a := range tc.steps {
				waitText(t, term, a.title, a.title)
				for _, key := range a.keys {
					if key == "drag" {
						mouseDrag(t, term, 18, 0, 22, 0, tuitest.MouseLeft, 0)
					} else {
						sendKeys(t, term, key)
					}
					if err := term.WaitStable(uiTimeout); err != nil {
						t.Fatal(err)
					}
				}
			}
			waitText(t, term, tc.end, tc.end)
			var finish []any
			switch tc.id {
			case "sidebar":
				finish = []any{"<"}
			case "floating":
				sendKeys(t, term, b, "g")
				waitText(t, term, "scratch view", "─ scratch ─")
				finish = []any{b, "g"}
			case "tiling":
				finish = []any{b, "z"}
			case "previews":
				finish = []any{tuitest.Tab}
			case "commands":
				finish = []any{b}
			}
			if finish != nil {
				sendKeys(t, term, finish...)
				waitGone(t, term, "the final action closes the tour", tc.end)
				waitGone(t, term, "the final card closes", "Skip")
				return
			}
			sendKeys(t, term, tuitest.Esc)
			waitGone(t, term, "Esc closes the tour", tc.end)
		})
	}
}

func TestTourPaneMenuMouse(t *testing.T) {
	base := t.TempDir()
	writeConfig(t, base, "[startup]\ndaemon = true\ntiled = true\n")
	term := startIn(t, base, startOpts{cols: 120, rows: 34, daemonDefault: true})
	waitBoot(t, term)
	newWindow(t, term)
	mustCLI(t, base, "tour", "tiling")
	waitText(t, term, "split card", "Split right", "Next")
	mouseClick(t, term, 75, 0, tuitest.MouseRight, 0)
	waitText(t, term, "pane menu", "Split down", "Toggle zoom")
	clickLastOnText(t, term, "Split right", 72)
	waitText(t, term, "width card", "Change the width")
	mouseDrag(t, term, 59, 12, 53, 12, tuitest.MouseLeft, 0)
	waitText(t, term, "swap card", "Swap places")
}

func TestTourFilesMouse(t *testing.T) {
	base, dir := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "lesson.md"), []byte("# First page\n"), 0600); err != nil {
		t.Fatal(err)
	}
	writeConfig(t, base, "[startup]\ndaemon = true\ntiled = true\n")
	term := startIn(t, base, startOpts{cols: 120, rows: 34, daemonDefault: true, dir: dir})
	waitBoot(t, term)
	newWindow(t, term)
	mustCLI(t, base, "tour", "files")
	waitText(t, term, "Files opens", "The Files page", "lesson.md")
	clickOnText(t, term, "Next")
	waitText(t, term, "preview step", "Look at a file")
	clickOnText(t, term, "lesson.md")
	mouseClick(t, term, 6, 31, tuitest.MouseLeft, 0)
	waitText(t, term, "second side", "Open a second side")
	clickTourButton(t, term, "Split")
	waitText(t, term, "after split", "Copy to the other side")
}

func TestTourSidebarMouse(t *testing.T) {
	base := t.TempDir()
	writeConfig(t, base, "[startup]\ndaemon = true\ntiled = true\n[appearance.sidebar]\nenabled = true\nposition = \"left\"\nwidth = 28\nsections = \"sessions,terminals\"\n")
	term := startIn(t, base, startOpts{cols: 120, rows: 34, daemonDefault: true})
	waitBoot(t, term)
	newWindow(t, term)
	mustCLI(t, base, "tour", "sidebar")
	waitText(t, term, "toggle card", "Find the sidebar")
	clickTourButton(t, term, "Toggle")
	waitGone(t, term, "hidden sidebar", "terminals")
	clickTourButton(t, term, "Toggle")
	waitText(t, term, "focus card", "Focus the sidebar")
	mouseClick(t, term, 6, 16, tuitest.MouseLeft, 0)
	waitText(t, term, "session card", "Sessions and panes")
	clickOnText(t, term, "Next")
	waitText(t, term, "cursor card", "Move between rows")
	clickOnText(t, term, "Terminal ")
	waitText(t, term, "menu card", "Open a row menu")
	mouseClick(t, term, 6, 1, tuitest.MouseRight, 0)
	waitText(t, term, "menu", "Rename")
	waitText(t, term, "resize card", "Resize the sidebar")
	mouseDrag(t, term, 27, 12, 34, 12, tuitest.MouseLeft, 0)
	waitGone(t, term, "the sidebar tour", "Resize the sidebar")
}

func TestTourFileKinds(t *testing.T) {
	for _, mode := range []string{"mouse", "keys"} {
		t.Run(mode, func(t *testing.T) {
			base, dir := t.TempDir(), t.TempDir()
			var b bytes.Buffer
			if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 6, 4))); err != nil {
				t.Fatal(err)
			}
			for name, data := range map[string][]byte{"a.png": b.Bytes(), "b.md": []byte("# Example\n"), "c.go": []byte("package example\n")} {
				if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			writeConfig(t, base, "[startup]\ndaemon = true\ntiled = true\n")
			term := startIn(t, base, startOpts{cols: 120, rows: 34, daemonDefault: true, dir: dir})
			waitBoot(t, term)
			newWindow(t, term)
			mustCLI(t, base, "tour", "previews")
			waitText(t, term, "first card", "Open Files")
			sendKeys(t, term, tuitest.Ctrl('b'), "f")
			for i, step := range []struct{ title, file string }{{"Pictures", "a.png"}, {"Read Markdown", "b.md"}, {"Read code", "c.go"}} {
				waitText(t, term, step.title, step.title, step.file)
				if mode == "mouse" {
					clickOnText(t, term, step.file)
					mouseClick(t, term, 6, 31, tuitest.MouseLeft, 0)
				} else {
					if i > 0 {
						sendKeys(t, term, "j")
					}
					sendKeys(t, term, " ")
				}
			}
			waitText(t, term, "after three previews", "Open two sides")
		})
	}
}

func TestTourMachine(t *testing.T) {
	requireReal(t, "links two test daemons")
	for _, mode := range []string{"keys", "mouse"} {
		t.Run(mode, func(t *testing.T) {
			base, remote := t.TempDir(), remoteMachine(t)
			dir := filepath.Join(base, "HOME")
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			writeRemoteConfig(t, remote, relayFilesPolicy)
			ssh := writeFakeSSHTo(t, base, remote)
			writeOneHostConfig(t, base, tuiosBin)
			mustCLI(t, remote, "new", "far-shell", "--detach")
			if err := os.WriteFile(filepath.Join(dir, "sample.txt"), []byte("Example"), 0600); err != nil {
				t.Fatal(err)
			}
			term := startIn(t, base, startOpts{args: []string{"new", "home"}, env: []string{"TUIOS_SSH=" + ssh}, cols: 120, rows: 34, dir: dir})
			waitBoot(t, term)
			waitForHostListing(t, base, func(s string) bool { return containsAll(s, "build", "up") }, "the test host did not connect")
			mustCLI(t, base, "tour", "previews")
			waitText(t, term, "first card", "Open Files")
			if mode == "mouse" {
				clickTourButton(t, term, "Open")
			} else {
				sendKeys(t, term, tuitest.Ctrl('b'), "f")
			}
			waitText(t, term, "two sides card", "Open two sides", "sample.txt")
			if mode == "mouse" {
				clickTourButton(t, term, "Split")
			} else {
				sendKeys(t, term, "\\")
			}
			waitText(t, term, "switch card", "Switch sides")
			if mode == "keys" {
				sendKeys(t, term, tuitest.Tab)
			} else {
				clickOnText(t, term, "sample.txt")
			}
			waitText(t, term, "machine card", "Use another machine")
			if mode == "keys" {
				sendKeys(t, term, "M")
			} else {
				clickOnText(t, term, "this machine")
			}
			waitText(t, term, "host picker", "Show this side on", "build")
			waitGone(t, term, "machine card", "Use another machine")
		})
	}
}

func TestTourEmptyDesktop(t *testing.T) {
	base := t.TempDir()
	writeConfig(t, base, "[startup]\ndaemon = true\ntiled = false\n")
	term := startIn(t, base, startOpts{cols: 120, rows: 34, daemonDefault: true})
	waitBoot(t, term)
	mustCLI(t, base, "tour", "start")
	waitText(t, term, "empty desktop", "Open a pane")
	sendKeys(t, term, "n")
	waitText(t, term, "first pane", "Open one more")
	sendKeys(t, term, "n")
	waitText(t, term, "second pane", "Move between panes")
	sendKeys(t, term, tuitest.Ctrl('b'), "n")
	waitText(t, term, "after switching panes", "The dock")
	sendKeys(t, term, tuitest.Enter)
	waitText(t, term, "menu card", "The menu")
	sendKeys(t, term, tuitest.Ctrl('b'))
	waitText(t, term, "after opening the menu", "Find the rest")
}

func TestTourCopySearch(t *testing.T) {
	base := t.TempDir()
	writeConfig(t, base, "[startup]\ndaemon = true\ntiled = true\n")
	term := startIn(t, base, startOpts{cols: 120, rows: 34, daemonDefault: true})
	waitBoot(t, term)
	newWindow(t, term)
	sendKeys(t, term, "i", "echo needle", tuitest.Enter)
	waitText(t, term, "pane output", "needle")
	mustCLI(t, base, "tour", "copy")
	waitText(t, term, "copy mode card", "Copy mode")
	sendKeys(t, term, tuitest.Ctrl('b'), "[")
	waitText(t, term, "cursor card", "Move around")
	sendKeys(t, term, tuitest.Enter)
	waitText(t, term, "search card", "Find a word")
	sendKeys(t, term, "/", "needle", tuitest.Enter)
	waitText(t, term, "after the search", "Copy text")
	sendKeys(t, term, tuitest.Esc)
	waitGone(t, term, "Esc closes copy mode", "COPY")
}

func TestTourNarrowSide(t *testing.T) {
	for _, tc := range []struct{ id, title, next string }{
		{"folders", "Compare the lists", ""},
		{"transfers", "Return to the source", "Choose files"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			base := t.TempDir()
			writeConfig(t, base, "[startup]\ndaemon = true\ntiled = true\n")
			term := startIn(t, base, startOpts{cols: 80, rows: 24, daemonDefault: true, dir: t.TempDir()})
			waitBoot(t, term)
			newWindow(t, term)
			mustCLI(t, base, "tour", tc.id)
			if tc.id == "folders" {
				waitText(t, term, "first card", "Show hidden files")
				clickTourButton(t, term, "Toggle")
				waitText(t, term, "second card", "Restore the list")
				clickTourButton(t, term, "Toggle")
				waitText(t, term, "second folder", "Choose two folders")
			} else {
				waitText(t, term, "destination", "Choose the destination")
			}
			clickTourButton(t, term, "Split")
			if tc.id == "folders" {
				waitText(t, term, "folder navigation", "Change one folder")
				clickOnText(t, term, "Next")
			}
			waitText(t, term, "switch card", tc.title)
			x, y := findOnScreen(t, term, "1  ")
			mouseClick(t, term, x+3, y, tuitest.MouseLeft, 0)
			if tc.next != "" {
				waitText(t, term, "after switching", tc.next)
				clickTourButton(t, term, "Next")
				waitText(t, term, "progress", "Check progress")
				clickTourButton(t, term, "Open")
				waitText(t, term, "transfers", "Resume a copy")
			} else {
				waitGone(t, term, "the last card", tc.title)
			}
		})
	}
}

func checkPracticeList(t *testing.T, term *tuitest.Terminal, at int) {
	t.Helper()
	want := []string{"● work 1/build", "● work 1/build/draft 0", "● work 1/build/review 0", "work 0/● review 1/build", "work 0/review 1/build", "work 0/● review 1/build", "No sessions"}
	x, y := findOnScreen(t, term, "Practice sessions")
	screen := term.Screen()
	var rows []string
	for i := y + 2; i < y+6; i++ {
		line := []rune(screen.Line(i) + strings.Repeat(" ", x+20))
		row := strings.Join(strings.Fields(string(line[x:x+20])), " ")
		if row != "" {
			rows = append(rows, row)
		}
	}
	if got := strings.Join(rows, "/"); got != want[at] {
		t.Fatalf("practice after %d actions: got %q, want %q\n%s", at, got, want[at], screen.Text())
	}
}

func TestTourManage(t *testing.T) {
	for _, mode := range []string{"keys", "mouse"} {
		t.Run(mode, func(t *testing.T) {
			base := t.TempDir()
			writeConfig(t, base, "[startup]\ndaemon = true\ntiled = true\n[appearance]\nmotion = \"none\"\n")
			cols, rows := 120, 34
			if mode == "mouse" {
				cols, rows = 80, 24
			}
			term := startIn(t, base, startOpts{cols: cols, rows: rows, daemonDefault: true})
			waitBoot(t, term)
			newWindow(t, term)
			before := mustCLI(t, base, "list-windows")
			mustCLI(t, base, "tour", "manage")
			for i, step := range []struct{ title, button string }{
				{"Create a session", "Create"}, {"Rename a session", "Rename"}, {"Move one pane", "Move"}, {"Detach from a session", "Detach"}, {"Restore a session", "Restore"}, {"Close a session", "Close"},
			} {
				waitText(t, term, step.title, step.title, step.button, "enter", "Practice sessions")
				checkPracticeList(t, term, i)
				saveTourFrame(t, term, "manage", i+1)
				if mode == "keys" {
					sendKeys(t, term, tuitest.Enter)
				} else {
					clickTourButton(t, term, step.button)
				}
				waitText(t, term, "practice result", step.title, "Done")
				checkPracticeList(t, term, i+1)
				saveTourFrame(t, term, "manage-after", i+1)
			}
			waitGone(t, term, "practice closes", "Close a session")
			if got := mustCLI(t, base, "list-windows"); got != before {
				t.Fatalf("session changed from %q to %q", before, got)
			}
		})
	}
}

func clickTourButton(t *testing.T, term *tuitest.Terminal, label string) {
	t.Helper()
	s := term.Screen()
	_, rows := s.Size()
	for y := rows - 1; y >= 0; y-- {
		line := s.Line(y)
		if i := strings.LastIndex(line, label); i >= 0 && strings.Contains(line, "●") {
			mouseClick(t, term, len([]rune(line[:i])), y, tuitest.MouseLeft, 0)
			return
		}
	}
	t.Fatalf("missing %s button\n%s", label, s.Text())
}
