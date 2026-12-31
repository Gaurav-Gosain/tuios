package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/cellconv"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/charmbracelet/x/ansi"
)

func TestSettingsDescriptionsFitTheAvailableColumns(t *testing.T) {
	m := newNarrowOS(t, 120, 40)
	m.ShowSettings = true
	m.SidebarAgentsSeen = true
	open := true
	m.settingsAgentsOpen = &open
	cats := m.settingsCategories()
	seen := map[int]bool{}
	for cols := 16; cols <= 200; cols++ {
		m.Width, m.EffectiveWidth = cols, cols
		room := max(m.panelWidth(settingsMaxInnerWidth)-2, 1)
		if seen[room] {
			continue
		}
		seen[room] = true
		for i, cat := range cats {
			m.SettingsCategory = i
			for j, item := range cat.Items {
				m.settingsList.Cursor = j
				cfg := m.settingsOverlay(cats, nil)
				lines := cfg.DetailFor(room)
				if len(lines) != settingsDescLines {
					t.Fatalf("%s has %d description lines.", item.Label, len(lines))
				}
				for _, line := range lines {
					if w := ansi.StringWidth(line); w > room {
						t.Fatalf("At %d columns, the description for %q uses %d cells. Only %d fit.", cols, item.Label, w, room)
					}
				}
			}
		}
	}
}

func TestScrollbackCopyUsesBothSearchColors(t *testing.T) {
	m := newNarrowOS(t, 80, 24)
	m.Settings.SearchBg, m.Settings.SearchFg = "#887722", "#221100"
	m.Settings.MatchBg, m.Settings.MatchFg = "#114477", "#ffffff"
	q := &scrollbackCopy{quickLookCopy: newQuickLookCopy([]string{"me me"}, 12, 1, false)}
	q.cm = terminal.CopyMode{Active: true, State: terminal.CopyModeNormal, CursorX: 2, CurrentMatch: 1,
		SearchMatches: []terminal.SearchMatch{{Line: 0, StartX: 0, EndX: 2}, {Line: 0, StartX: 3, EndX: 5}}}
	m.drawScrollbackCopy(q, configInk("#cccccc"), 0, true)
	for _, tc := range []struct {
		x      int
		fg, bg string
	}{{0, m.Settings.SearchFg, m.Settings.SearchBg}, {3, m.Settings.MatchFg, m.Settings.MatchBg}} {
		for x := tc.x; x < tc.x+2; x++ {
			cell := q.canvas.buf.Row(0)[x]
			st := q.canvas.tab.StyleOf(cell.Style)
			if st.Fg == st.Bg || st.Fg != cellconv.Color(configInk(tc.fg)) || st.Bg != cellconv.Color(configInk(tc.bg)) {
				t.Fatalf("Search colors differ at column %d. Got %v and %v.", x, st.Fg, st.Bg)
			}
		}
	}
}
