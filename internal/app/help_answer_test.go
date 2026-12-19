//go:build !js

package app

import (
	"strings"
	"testing"
)

// TestPaletteFindsHelp: words in the palette find sections of the guide.
// A ? query shows only help rows, and enter on one opens the help panel.
func TestPaletteFindsHelp(t *testing.T) {
	m := newNarrowOS(t, 140, 44)
	rows := m.paletteHelpRows("?send mail to an agent")
	if len(rows) == 0 {
		t.Fatal("a ? query found no help")
	}
	if rows[0].Name != "Leaving a message" {
		t.Errorf("best help row = %q, want Leaving a message", rows[0].Name)
	}
	if got := m.paletteHelpRows("ab"); len(got) != 0 {
		t.Errorf("a two letter query found %d help rows", len(got))
	}
	rows[0].Run(m)
	if !m.HelpAnswerOpen() {
		t.Fatal("the help row opened no panel")
	}
	content, geo, _ := m.renderHelpAnswer()
	if content == "" || geo.Width == 0 {
		t.Fatal("the help panel drew nothing")
	}
	if len(m.helpAnswer.results) > 1 {
		m.HelpAnswerKey("right")
		if m.helpAnswer.at != 1 {
			t.Errorf("right moved to match %d, want 1", m.helpAnswer.at)
		}
	}
	if src := m.helpAnswer.md.Source; src == "" || strings.HasPrefix(src, "#") {
		t.Errorf("the panel body should be the section without its heading: %q", src)
	}
	m.HelpAnswerKey("esc")
	if m.HelpAnswerOpen() {
		t.Fatal("esc did not close the help panel")
	}
}
