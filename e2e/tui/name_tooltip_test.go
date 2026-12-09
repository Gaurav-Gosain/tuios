package tuie2e

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/tuitest"
)

const (
	cutSession  = "integration-checks-for-the-west-region"
	cutTerminal = "nightly-benchmark-runner-on-staging"
)

func nameTooltipRail(t *testing.T, tooltips bool) (*tuitest.Terminal, string) {
	t.Helper()
	cfg := "[appearance.sidebar]\nenabled = true\nwidth = 24\nsections = \"sessions,terminals\"\n"
	if !tooltips {
		cfg += "tooltips = false\n"
	}
	term, base := railClient(t, cutSession, cfg, startOpts{cols: 120, rows: 30})
	renameWindow(t, term, cutTerminal)
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return cutRailRow(s, "integration") >= 0 && cutRailRow(s, "nightly") >= 0
	}, uiTimeout); err != nil {
		t.Fatalf("the rail never drew both cut rows: %v\n%s", err, term.Snapshot())
	}
	return term, base
}

func cutRailRow(s tuitest.Screen, text string) int {
	_, rows := s.Size()
	for y := range rows {
		line := []rune(s.Line(y))
		if strings.Contains(string(line[:min(24, len(line))]), text) {
			return y
		}
	}
	return -1
}

func hoverRail(t *testing.T, term *tuitest.Terminal, row int) {
	t.Helper()
	sendMouse(t, term, "hover the rail row", tuitest.MouseEvent{
		Col: 8, Row: row, Button: tuitest.MouseNone, Action: tuitest.MouseMove,
	})
}

// TestRailCutNameShowsInATooltip: the rail and the dock cut a name that does
// not fit its columns and end it with an ellipsis. Resting the pointer on such
// a row shows the whole name in a tooltip, under appearance.sidebar.tooltips.
//
// Negative control: with the Cut field of the rail hits never set, both cases
// fail with the whole name absent beside the rail.
func TestRailCutNameShowsInATooltip(t *testing.T) {
	for _, tc := range []struct {
		name, text, find string
	}{
		{"session row", cutSession, "integration"},
		{"terminal row", cutTerminal, "nightly"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			term, _ := nameTooltipRail(t, true)
			row := cutRailRow(term.Screen(), tc.find)
			if strings.Contains(term.Screen().Line(row), tc.text) {
				t.Fatalf("the whole name is on the row before any hover, so the hover cannot be read:\n%s", term.Snapshot())
			}
			hoverRail(t, term, row)
			err := term.WaitFor(func(s tuitest.Screen) bool {
				line := []rune(s.Line(row))
				return len(line) > 24 && strings.Contains(string(line[24:]), tc.text)
			}, 3*time.Second)
			dir := artifactDir(t)
			saveArtifact(t, term, dir, "hover")
			savePNG(t, term.Screen(), hostPalette(t, ""), dir, "hover")
			if err != nil {
				t.Fatalf("hovering a cut %s never showed the whole name beside the rail: %v\n%s", tc.name, err, term.Snapshot())
			}
		})
	}
}

func TestRailCutNameTooltipFollowsTheSetting(t *testing.T) {
	term, _ := nameTooltipRail(t, false)
	hoverRail(t, term, cutRailRow(term.Screen(), "integration"))
	stayTrue(t, "the whole name stays hidden on hover with appearance.sidebar.tooltips off", time.Second, func() (bool, string) {
		return !strings.Contains(term.Screen().Text(), cutSession+" "), term.Snapshot()
	})
}

func TestRailNameThatFitsShowsNoTooltip(t *testing.T) {
	term, base := railClient(t, "short", "[appearance.sidebar]\nenabled = true\nwidth = 24\nsections = \"sessions\"\n",
		startOpts{cols: 120, rows: 30})
	_ = base
	row := cutRailRow(term.Screen(), "short")
	if row < 0 {
		t.Fatalf("the rail drew no row for the session:\n%s", term.Snapshot())
	}
	hoverRail(t, term, row)
	stayTrue(t, "a name that fits shows no tooltip on hover", time.Second, func() (bool, string) {
		line := []rune(term.Screen().Line(row))
		return len(line) <= 24 || !strings.Contains(string(line[24:]), "short"), term.Snapshot()
	})
}

// TestDockCutNameShowsInATooltip: three long names do not fit the dock at 120
// columns even with no live message, so the dock cuts each of them. One window
// stays open, because with every window minimized the welcome card takes the
// pointer. Hovering a cut entry shows its whole name on the row above the dock.
//
// Negative control: with the Cut field of the dock hits never set, the test
// fails with the whole name absent above the dock.
func TestDockCutNameShowsInATooltip(t *testing.T) {
	names := []string{
		"feature/dock-row-capacity-check-for-wide-names",
		"refactor/another-quite-long-branch-name-here",
		"release/candidate-build-for-the-next-version",
	}
	long := names[0]
	base := t.TempDir()
	writeConfig(t, base, "[appearance]\n")
	if out, err := tuiosCLI(t, base, "new", "dockcut", "--detach"); err != nil {
		t.Fatalf("create session: %v: %s", err, out)
	}
	term := attachIn(t, base, "dockcut", startOpts{cols: 120, rows: 24})
	for i, name := range names {
		if i > 0 {
			newWindow(t, term)
		}
		renameWindow(t, term, name)
		if err := term.SendKeys("m"); err != nil {
			t.Fatalf("minimize %s: %v", name, err)
		}
		if err := term.WaitFor(func(s tuitest.Screen) bool {
			return strings.Contains(dockRow(s), name[:8])
		}, uiTimeout); err != nil {
			t.Fatalf("the minimized window %s never reached the dock: %v\n%s", name, err, term.Snapshot())
		}
	}
	newWindow(t, term)

	var col, row int
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		row = dockRowIndex(s)
		line := s.Line(row)
		at := strings.Index(line, "feature/")
		col = utf8.RuneCountInString(line[:max(at, 0)])
		return at >= 0 && strings.Contains(line, "release/") && !strings.Contains(line, "mode") &&
			!strings.Contains(line, "Window")
	}, uiTimeout); err != nil {
		t.Fatalf("the dock never settled with all three entries: %v\n%s", err, term.Snapshot())
	}
	if strings.Contains(term.Screen().Text(), long) {
		t.Fatalf("the whole name is on screen before any hover, so the hover cannot be read:\n%s", term.Snapshot())
	}
	sendMouse(t, term, "hover the dock entry", tuitest.MouseEvent{
		Col: col + 1, Row: row, Button: tuitest.MouseNone, Action: tuitest.MouseMove,
	})
	err := term.WaitFor(func(s tuitest.Screen) bool {
		r := dockRowIndex(s)
		return r > 0 && strings.Contains(s.Line(r-1), long) && !strings.Contains(s.Line(r), long)
	}, 3*time.Second)
	dir := artifactDir(t)
	saveArtifact(t, term, dir, "hover")
	savePNG(t, term.Screen(), hostPalette(t, ""), dir, "hover")
	if err != nil {
		t.Fatalf("hovering a cut dock entry never showed the whole name above the dock: %v\n%s", err, term.Snapshot())
	}
}
