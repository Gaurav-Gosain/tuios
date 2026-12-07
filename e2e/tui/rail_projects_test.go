package tuie2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

const railProjectsConfig = `[appearance.sidebar]
enabled = true
position = "left"
width = 28
sections = "sessions:20,projects,terminals"
`

func gitInit(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init %s: %v: %s", dir, err, out)
	}
}

func paneIn(t *testing.T, term *tuitest.Terminal, name, dir, marker string) {
	t.Helper()
	renameWindow(t, term, name)
	enterTerminalMode(t, term)
	runInShell(t, term, "cd "+dir+` && printf '\033]7;file://%s\033\\%s\n' "$PWD" `+splitMarker(marker), marker, uiTimeout)
	leaveTerminalMode(t, term)
}

func railProjects(t *testing.T, config string) (*tuitest.Terminal, string) {
	t.Helper()
	base := t.TempDir()
	killDaemon(t, base)
	writeConfig(t, base, config)
	gitInit(t, workDirIn(t, base))
	if out, err := tuiosCLI(t, base, "new", "proj", "--detach"); err != nil {
		t.Fatalf("create proj: %v: %s", err, out)
	}
	term := startIn(t, base, startOpts{cols: 120, rows: 40, args: []string{"attach", "proj"}})
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return countWindows(s) == 1 && strings.Contains(s.Text(), sidebarHeader)
	}, bootTimeout); err != nil {
		t.Fatalf("client never attached with the rail up: %v\n%s", err, term.Snapshot())
	}
	if err := term.SendKeys(tuitest.Alt(tuitest.Esc)); err != nil {
		t.Fatalf("normalise to window mode: %v", err)
	}
	waitWindowMode(t, term)
	alpha, beta := filepath.Join(base, "alpha"), filepath.Join(base, "beta")
	gitInit(t, alpha)
	gitInit(t, beta)
	paneIn(t, term, "PANEA", alpha, "inalpha")
	newWindow(t, term)
	paneIn(t, term, "PANEB", beta, "inbeta")
	newWindow(t, term)
	paneIn(t, term, "PANEC", filepath.Join(alpha, "sub"), "insub")
	return term, base
}

func projectRows(s tuitest.Screen) []string {
	top := railHeaderRow(s, "projects")
	if top < 0 {
		return nil
	}
	end := railHeaderRow(s, "terminals")
	if end < top {
		_, end = s.Size()
	}
	var out []string
	for r := top + 1; r < end; r++ {
		if text := railRowText(s, r); strings.Trim(text, "─ ") != "" {
			out = append(out, text)
		}
	}
	return out
}

func projectsAre(want ...string) func(tuitest.Screen) bool {
	return func(s tuitest.Screen) bool {
		got := projectRows(s)
		if len(got) != len(want) {
			return false
		}
		for i := range want {
			if !strings.Contains(got[i], want[i]) {
				return false
			}
		}
		return true
	}
}

// TestRailProjectsGroupsPanesByRepository: the projects section puts each
// pane under the repository its shell is in. A pane in a folder inside a
// repository goes under that repository, not under the folder.
//
// The fixture starts the session in a checkout of its own, so the daemon
// records it as a session in the main checkout of that repository. No pane
// stays there, so that repository must not take them.
//
// How it could pass wrongly, and what stops it: the rows found in the
// terminals section below. The rows are read only between the projects header
// and the terminals header, and the order is header, its panes, next header.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "Rail projects section").
func TestRailProjectsGroupsPanesByRepository(t *testing.T) {
	term, base := railProjects(t, railProjectsConfig)
	dir := artifactDir(t)
	if err := term.WaitFor(projectsAre("alpha", "PANEA", "PANEC", "beta", "PANEB"), uiTimeout); err != nil {
		out, _ := tuiosCLI(t, base, "list-windows", "--json", "-s", "proj")
		t.Fatalf("ASSERTION: the projects section is %q, want alpha with PANEA and PANEC, then beta with PANEB: %v\n%s\nlist-windows: %s",
			projectRows(term.Screen()), err, term.Snapshot(), out)
	}
	saveArtifact(t, term, dir, "projects")
	alive(t, term, "after reading the projects section")
}

// TestRailProjectsFoldsAProject: a click on a project's row folds its panes
// away and shows how many it holds, and a second click opens it again.
//
// How it could pass wrongly, and what stops it: the panes moving out of view
// for another reason, such as the section running out of lines. The rail has
// forty rows for five, and the second click must bring them back.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "Rail projects section").
func TestRailProjectsFoldsAProject(t *testing.T) {
	term, _ := railProjects(t, railProjectsConfig)
	dir := artifactDir(t)
	if err := term.WaitFor(projectsAre("alpha", "PANEA", "PANEC", "beta", "PANEB"), uiTimeout); err != nil {
		t.Fatalf("the projects section never settled: %q: %v\n%s", projectRows(term.Screen()), err, term.Snapshot())
	}
	s := term.Screen()
	clickAt(t, term, 5, railHeaderRow(s, "projects")+1, 1)
	if err := term.WaitFor(projectsAre("alpha", "beta", "PANEB"), uiTimeout); err != nil {
		t.Fatalf("ASSERTION: a click on alpha did not fold it: %q: %v\n%s", projectRows(term.Screen()), err, term.Snapshot())
	}
	if row := projectRows(term.Screen())[0]; !strings.Contains(row, "2") {
		t.Fatalf("ASSERTION: the folded alpha row %q does not say it holds 2 panes\n%s", row, term.Snapshot())
	}
	saveArtifact(t, term, dir, "folded")
	s = term.Screen()
	clickAt(t, term, 5, railHeaderRow(s, "projects")+1, 1)
	if err := term.WaitFor(projectsAre("alpha", "PANEA", "PANEC", "beta", "PANEB"), uiTimeout); err != nil {
		t.Fatalf("ASSERTION: a second click on alpha did not open it: %q: %v\n%s", projectRows(term.Screen()), err, term.Snapshot())
	}
	alive(t, term, "after folding a project")
}

// TestRailProjectsClickFocusesThePane: a click on a pane's row in the
// projects section focuses that pane.
//
// How it could pass wrongly, and what stops it: the pane already focused.
// PANEC has the focus when the click on PANEA is sent, and list-windows must
// first report PANEA as not focused.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "Rail projects section").
func TestRailProjectsClickFocusesThePane(t *testing.T) {
	term, base := railProjects(t, railProjectsConfig)
	if err := term.WaitFor(projectsAre("alpha", "PANEA", "PANEC", "beta", "PANEB"), uiTimeout); err != nil {
		t.Fatalf("the projects section never settled: %q: %v\n%s", projectRows(term.Screen()), err, term.Snapshot())
	}
	if shown, out := paneShown(t, base, "proj", "PANEA"); shown {
		t.Fatalf("the fixture has PANEA focused before the click\n%s", out)
	}
	s := term.Screen()
	clickAt(t, term, 8, railHeaderRow(s, "projects")+2, 1)
	waitPaneShown(t, term, base, "proj", "PANEA", "a click on PANEA in the projects section")
	alive(t, term, "after a click on a project pane")
}

// TestRailProjectsSettingsAddsTheSection: the projects section is off in the
// shipped layout, and the Sections editor in Settings puts it on the rail.
//
// How it could pass wrongly, and what stops it: a projects header there from
// the start. The rail must have no projects header before the editor is used.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "Rail projects section").
func TestRailProjectsSettingsAddsTheSection(t *testing.T) {
	term, _ := railProjects(t, `[appearance.sidebar]
enabled = true
position = "left"
width = 28
`)
	dir := artifactDir(t)
	if railHeaderRow(term.Screen(), "projects") >= 0 {
		t.Fatalf("the shipped layout already shows a projects section\n%s", term.Snapshot())
	}
	if err := term.SendKeys(tuitest.Ctrl('p')); err != nil {
		t.Fatal(err)
	}
	waitPaletteOpen(t, term, "for sections")
	if err := term.SendKeys("sections", tuitest.Enter); err != nil {
		t.Fatal(err)
	}
	if err := term.WaitForText("tab section", uiTimeout); err != nil {
		t.Fatalf("the palette did not open Settings on sections: %v\n%s", err, term.Snapshot())
	}
	if err := term.SendKeys(tuitest.Enter); err != nil {
		t.Fatal(err)
	}
	if err := term.WaitForText("Rail sections", uiTimeout); err != nil {
		t.Fatalf("the Sections editor did not open: %v\n%s", err, term.Snapshot())
	}
	off, _ := findText(t, term, "Not on the rail")
	var col, row int
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		_, rows := s.Size()
		for r := off + 1; r < rows; r++ {
			if c := strings.Index(s.Line(r), "projects"); c >= 0 {
				col, row = len([]rune(s.Line(r)[:c])), r
				return true
			}
		}
		return false
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the Sections editor has no projects row under Not on the rail: %v\n%s", err, term.Snapshot())
	}
	saveArtifact(t, term, dir, "editor")
	clickAt(t, term, col+1, row, 1)
	if err := term.SendKeys(tuitest.Esc); err != nil {
		t.Fatal(err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		top := railHeaderRow(s, "projects")
		return top >= 0 && strings.Contains(railRowText(s, top+1), "alpha") && strings.Contains(railRowText(s, top+2), "PANEA")
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the editor did not put the projects section on the rail: %v\n%s", err, term.Snapshot())
	}
	saveArtifact(t, term, dir, "added")
	alive(t, term, "after adding the projects section")
}
