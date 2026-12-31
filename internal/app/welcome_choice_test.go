package app

import (
	"os"
	"path/filepath"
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
		row := ansi.Strip(m.welcomeQuestionLines(74, 10, m.welcomeUI())[3])
		if !strings.Contains(row, "tmux keys") || !strings.Contains(row, tc.want) {
			t.Errorf("first choice = %q, want tmux with %s", row, tc.want)
		}
	}
}

func TestWelcomeFitsBesideTheSidebar(t *testing.T) {
	m := newNarrowOS(t, 80, 24)
	m.welcomeAsk = true
	m.presetHint = &presetSuggestion{}
	box := ansi.Strip(m.welcomeBox(64, 22))
	for _, want := range []string{"Click", "Ctrl+B", "tmux keys  ", "tmux pane", "tmux window"} {
		if !strings.Contains(box, want) {
			t.Errorf("welcome lost %q beside the sidebar", want)
		}
	}
	for _, row := range strings.Split(box, "\n") {
		if strings.HasPrefix(row, "╭") && !strings.HasSuffix(row, "╮") {
			t.Errorf("clipped welcome border %q", row)
		}
	}
}

func TestWelcomeTmuxConfigPrefix(t *testing.T) {
	for _, tc := range []struct{ line, want string }{
		{"set -g prefix C-a\r\n", "ctrl+a"},
		{"set-option -g prefix 'C-Space'; bind Space send-prefix\n", "ctrl+space"},
		{"set -g prefix C-a\nset -g prefix C-b\r\n", ""},
		{"set -g prefix C-a\n# set -g prefix C-c\n", "ctrl+a"},
		{"set -g prefix C-arrow\n", ""},
	} {
		path := filepath.Join(t.TempDir(), ".tmux.conf")
		if err := os.WriteFile(path, []byte(tc.line), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := tmuxPrefix(path); got != tc.want {
			t.Errorf("tmuxPrefix(%q) = %q, want %q", tc.line, got, tc.want)
		}
	}
}
