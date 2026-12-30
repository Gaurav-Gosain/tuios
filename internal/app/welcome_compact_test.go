package app

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestWelcomeCompactChoices(t *testing.T) {
	m := newNarrowOS(t, 80, 24)
	m.welcomeAsk = true
	m.presetHint = &presetSuggestion{}
	for _, size := range [][2]int{{48, 16}, {44, 10}, {37, 8}, {32, 6}} {
		w, h := size[0], size[1]
		box := m.welcomeBox(w, h)
		rows := strings.Split(ansi.Strip(box), "\n")
		if len(rows) > h {
			t.Errorf("%dx%d has %d rows", w, h, len(rows))
		}
		for _, row := range rows {
			if ansi.StringWidth(row) > w || strings.Contains(row, "╭") && !strings.Contains(row, "╮") {
				t.Errorf("%dx%d clips %q", w, h, row)
			}
		}
		m.recordWelcomeChoices(box, 0, 0)
		for i, c := range m.welcomeChoices() {
			found := false
			for y, row := range rows {
				if before, _, ok := strings.Cut(row, c.title); ok {
					found = m.WelcomeChoiceAt(ansi.StringWidth(before), y) == i
				}
			}
			if !found {
				t.Errorf("%dx%d cannot select %s", w, h, c.title)
			}
		}
	}
}
