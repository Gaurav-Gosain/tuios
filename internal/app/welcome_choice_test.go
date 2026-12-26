package app

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestWelcomeShowsTheTmuxPrefixItWillSave(t *testing.T) {
	for _, tc := range []struct{ leader, want string }{
		{"", "Ctrl+B"},
		{"ctrl+a", "Ctrl+A"},
		{"ctrl+space", "Ctrl+Space"},
	} {
		m := newNarrowOS(t, 80, 24)
		m.presetHint = &presetSuggestion{preset: "tmux", leader: tc.leader}
		row := ansi.Strip(m.welcomeQuestionLines(74, welcomeUI())[3])
		if !strings.Contains(row, "tmux keys") || !strings.Contains(row, tc.want) {
			t.Errorf("first choice = %q, want tmux with %s", row, tc.want)
		}
	}
}
