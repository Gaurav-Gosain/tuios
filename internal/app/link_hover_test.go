package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/hints"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

func linkTestOS(t *testing.T, body string) (*OS, *terminal.Window) {
	t.Helper()
	prev := config.Global.Links
	config.Global.Links = config.LinksAll
	t.Cleanup(func() { config.Global.Links = prev })

	win := newTestWindow(t, "aaaaaaaa1111", 60, 10)
	win.X, win.Y = 0, 0
	win.Workspace = 1
	win.WriteOutput([]byte(body))

	m := newTestOS(win)
	m.CurrentWorkspace = 1
	return m, win
}

func screenOf(win *terminal.Window, col, row int) (int, int) {
	off := win.BorderOffset()
	return win.X + off + col, win.Y + off + row
}

// TestLinkHoverFindsAMarkedRun checks that an OSC 8 hyperlink resolves to its
// address and to exactly the cells the program marked.
//
// The expected span is counted off the literal written below, never read back
// from the resolver: "see " is four cells, the label "docs" is four more, so the
// run is columns 4 through 7 and the URL is the one in the escape.
//
// Negative control, both confirmed red: with markedLinkAt returning the cell's
// own column as both ends of the run, the span assertions fail; with the OSC 8
// parse taking the parameters as the URL, which is the bug vt/osc.go
// carries a comment about, the address assertion fails.
func TestLinkHoverFindsAMarkedRun(t *testing.T) {
	const want = "https://example.com/docs"
	_, win := linkTestOS(t, "see \x1b]8;;"+want+"\x1b\\docs\x1b]8;;\x1b\\ here")

	link, ok := resolvePaneLink(win, 5, 0, &config.Global)
	if !ok {
		t.Fatal("no link resolved under a cell inside the marked run")
	}
	if link.URL != want {
		t.Errorf("URL = %q, want %q", link.URL, want)
	}
	if !link.Marked {
		t.Error("a run that came from OSC 8 did not report itself as marked")
	}
	if link.X0 != 4 || link.X1 != 7 || link.Y0 != 0 || link.Y1 != 0 {
		t.Errorf("run = rows %d..%d cols %d..%d, want row 0 cols 4..7",
			link.Y0, link.Y1, link.X0, link.X1)
	}

	for _, col := range []int{3, 8} {
		if _, ok := resolvePaneLink(win, col, 0, &config.Global); ok {
			t.Errorf("column %d resolved to a link; the run is 4..7", col)
		}
	}
}

// TestLinkHoverYieldsToAMouseTrackingGuest is the ownership rule.
//
// A pane in terminal mode whose program asked for mouse reporting owns the
// pointer: the click handler forwards to it, so underlining a link there would
// promise an action tuios is not going to take. The suppression has to be the
// same three-part test the click path applies, or the two disagree about who
// owns the same cell.
//
// Negative control: with guestOwnsPointer returning false unconditionally, the
// last assertion fails.
func TestLinkHoverYieldsToAMouseTrackingGuest(t *testing.T) {
	m, win := linkTestOS(t, "go to https://example.org/a now")
	m.Windows[0].Workspace = 1

	sx, sy := screenOf(win, 8, 0)
	if !m.LinkHoverAt(sx, sy) {
		t.Fatal("no link under the pointer before the guest asked for the mouse")
	}

	win.WriteOutput([]byte("\x1b[?1000h"))
	m.Mode = TerminalMode
	if !win.Terminal.HasMouseMode() {
		t.Fatal("the emulator did not record DECSET 1000")
	}
	if m.LinkHoverAt(sx, sy) {
		t.Error("the pointer picked up a link over a pane whose program is tracking the mouse")
	}

	m.Mode = WindowManagementMode
	if !m.LinkHoverAt(sx, sy) {
		t.Error("window management mode handed the pointer to the guest")
	}

	m.Mode = TerminalMode
	m.Settings.LinkHover = config.LinkHoverAlways
	if !m.LinkHoverAt(sx, sy) {
		t.Error("link_hover = always still suppressed the hover over a tracking guest")
	}
}

// TestUnfocusedPaneLeavesTheFastPathToUnderline pins the one line in
// renderTerminal that a link hover has to reach past. The emulator's own
// renderer has nowhere to put an underline, so a pane on that path draws no
// highlight at all.
//
// Negative control: with hasLinkRun dropped from the fast-path condition, this
// fails and the focused-pane test above still passes, which is exactly how the
// bug would have shipped.
func TestUnfocusedPaneLeavesTheFastPathToUnderline(t *testing.T) {
	m, win := linkTestOS(t, "go to https://example.org/a now")

	sx, sy := screenOf(win, 8, 0)
	if !m.LinkHoverAt(sx, sy) {
		t.Fatal("no link under the pointer")
	}
	out := m.renderTerminal(win, false, false)
	if !isUnderlined(out) {
		t.Errorf("an unfocused pane served the fast path and drew no underline:\n%q", out)
	}
}

// TestLinkHoverFollowsASoftWrap checks that a URL the guest broke across rows
// resolves whole, from either half.
//
// The pane's grid is 58 cells wide, so the prefix below puts the URL's tail on
// the next row with nothing between the halves. Hovering the first half used to
// offer the truncated address, and hovering the second half found no link at
// all, which is what `cat README.md` looks like on any URL longer than the pane.
func TestLinkHoverFollowsASoftWrap(t *testing.T) {
	const url = "https://img.shields.io/github/commit-activity/w/Gaurav-Gosain/tuios"
	const lead = "src="
	_, win := linkTestOS(t, lead+url)

	grid := win.Terminal.Width()
	if len(lead)+len(url) <= grid {
		t.Fatalf("the URL fits on one row (%d cells in a %d cell grid), so this test checks nothing",
			len(lead)+len(url), grid)
	}

	for _, probe := range []struct {
		name string
		x, y int
	}{
		{"first half", len(lead) + 4, 0},
		{"second half", 2, 1},
	} {
		link, ok := resolvePaneLink(win, probe.x, probe.y, &config.Global)
		if !ok {
			t.Errorf("%s: no link resolved", probe.name)
			continue
		}
		if link.URL != url {
			t.Errorf("%s: resolved %q, want %q", probe.name, link.URL, url)
		}
		if link.Y0 != 0 || link.X0 != len(lead) {
			t.Errorf("%s: run starts at (%d, %d), want (%d, 0)", probe.name, link.X0, link.Y0, len(lead))
		}
		if link.Y1 != 1 {
			t.Errorf("%s: run ends on row %d, want row 1", probe.name, link.Y1)
		}
		if wantX1 := len(lead) + len(url) - grid - 1; link.X1 != wantX1 {
			t.Errorf("%s: run ends at column %d, want %d", probe.name, link.X1, wantX1)
		}
	}
}

// TestLinkHoverDoesNotJoinTwoLines checks that two URLs on two lines stay two
// links, so following a wrap does not glue neighbouring output together.
//
// This is the case the one-row scan was protecting against, and the wrap rule
// has to keep protecting against it: the first line does not reach the pane's
// last column, so nothing carries onto the second.
func TestLinkHoverDoesNotJoinTwoLines(t *testing.T) {
	const first = "https://example.com/one"
	const second = "https://example.com/two"
	_, win := linkTestOS(t, first+"\r\n"+second+"\r\n")

	for _, probe := range []struct {
		y    int
		want string
	}{{0, first}, {1, second}} {
		link, ok := resolvePaneLink(win, 4, probe.y, &config.Global)
		if !ok {
			t.Errorf("row %d: no link resolved", probe.y)
			continue
		}
		if link.URL != probe.want {
			t.Errorf("row %d: resolved %q, want %q", probe.y, link.URL, probe.want)
		}
		if link.Y0 != probe.y || link.Y1 != probe.y {
			t.Errorf("row %d: the run spans rows %d to %d, want one row", probe.y, link.Y0, link.Y1)
		}
	}
}

// TestLinkHoverDoesNotJoinAFullLineToTheNext is the case a full last column
// cannot tell from a wrap: a line exactly as wide as the pane, ended with a
// newline, then a line that starts with text a URL could carry on into. The
// two are two lines, and the URL on the first must not take the second.
//
// Negative control: joining on a full last column, as this did before the
// emulator recorded wraps, resolves the URL with "tail/more" glued on.
func TestLinkHoverDoesNotJoinAFullLineToTheNext(t *testing.T) {
	const grid = 58
	head := "go https://example.com/"
	first := head + strings.Repeat("a", grid-len(head))
	_, win := linkTestOS(t, first+"\r\ntail/more\r\n")
	if w := win.Terminal.Width(); w != grid {
		t.Fatalf("the grid is %d columns, the test assumes %d", w, grid)
	}
	link, ok := resolvePaneLink(win, len(head)+2, 0, &config.Global)
	if !ok {
		t.Fatal("no link resolved")
	}
	if want := first[3:]; link.URL != want {
		t.Errorf("resolved %q, want %q", link.URL, want)
	}
	if link.Y1 != 0 {
		t.Errorf("the run ends on row %d, want row 0", link.Y1)
	}
}

func TestPointerOverLinkMatchesFullResolve(t *testing.T) {
	dir := t.TempDir()
	content := strings.Join([]string{
		"plain text with spaces   and 12345",
		"see https://example.com/a/b and http://x.y/z ok",
		"prefix " + "https://wrapped.example.com/" + strings.Repeat("x", 40) + "/end",
		"\x1b]8;;https://osc8.example.com\x1b\\clicked link\x1b]8;;\x1b\\ normal",
		"日本語 https://wide.example.com/c 🚀 /etc/hosts ./sub/file.go:12",
		"ticket PROJ-123 and plain",
	}, "\r\n")

	checkAll := func(t *testing.T, m *OS, win *terminal.Window) {
		t.Helper()
		for y := range win.ContentHeight() {
			for x := range win.ContentWidth() {
				sx, sy := win.X+win.BorderOffset()+x, win.Y+win.BorderOffset()+y
				got := m.PointerOverLink(sx, sy)
				_, okLink := resolvePaneLink(win, x, y, &m.Settings)
				_, okPath := m.panePathAt(win, x, y, pathPeek)
				want := okLink || okPath
				if got != want {
					t.Fatalf("cell (%d,%d): PointerOverLink=%v, full resolve=%v (link=%v path=%v)", x, y, got, want, okLink, okPath)
				}
			}
		}
	}

	m, win := linkTestOS(t, content)
	win.Cwd = "file://" + dir
	checkAll(t, m, win)

	win.LockIO()
	_, _ = win.Terminal.Write([]byte("\x1b[1;1Hnow https://mutated.example.com/1"))
	win.UnlockIO()
	checkAll(t, m, win)

	rules, errs := hints.CompileLinkRules([]hints.LinkRuleSpec{{Regex: `PROJ-(\d+)`, URL: "https://tracker.example.com/$1"}})
	if len(errs) > 0 {
		t.Fatalf("compile rules: %v", errs)
	}
	m.Settings.LinkRules = rules
	checkAll(t, m, win)

	m.Settings.LinkRules = nil
	win.LockIO()
	for i := range 30 {
		_, _ = win.Terminal.Write([]byte(strings.Repeat("scroll line ", 2) + "https://sb.example.com/p" + string(rune('a'+i%26)) + "\r\n"))
	}
	win.UnlockIO()
	win.ScrollbackOffset = 5
	checkAll(t, m, win)
}
