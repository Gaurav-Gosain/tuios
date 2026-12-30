package app

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestWelcomeInsideTmux(t *testing.T) {
	m := newNarrowOS(t, 80, 24)
	m.Client = ClientLocal
	m.welcomeAsk = true
	m.presetHint = &presetSuggestion{}
	check := func(want bool) {
		t.Helper()
		box := ansi.Strip(m.welcomeBox(64, 22))
		if strings.Contains(box, "Ctrl+B twice") != want {
			t.Errorf("want the tmux hint %t:\n%s", want, box)
		}
	}
	t.Setenv("TMUX", "")
	check(false)
	t.Setenv("TMUX", "/tmp/example,123,0")
	check(true)
	if box := ansi.Strip(m.welcomeBox(44, 10)); !strings.Contains(box, "Press Ctrl+B twice.") {
		t.Errorf("missing the second prefix on the compact screen:\n%s", box)
	}
	for _, size := range [][2]int{{34, 10}, {44, 10}, {64, 22}} {
		box := ansi.Strip(m.welcomeBox(size[0], size[1]))
		if strings.Count(box, "Ctrl+B twice") != 1 {
			t.Errorf("expected one tmux hint at %v:\n%s", size, box)
		}
	}
	m.Settings.LeaderKey = "ctrl+a"
	check(false)
	m.Settings.LeaderKey = "ctrl+b"
	m.Client = ClientSSH
	check(false)
	m.Client = ClientBrowser
	check(false)
	m.Client = ClientLocal
	m.presetHint = &presetSuggestion{preset: "tmux", leader: "ctrl+a"}
	check(false)
	m.presetHint = &presetSuggestion{preset: "tmux"}
	check(true)
	m.welcomeAsk = false
	check(false)
}
