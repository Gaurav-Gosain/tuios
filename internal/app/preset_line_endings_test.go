package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWelcomeReadsPrefixWithEitherLineEnding(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".tmux.conf")
	for _, tc := range []struct{ input, want string }{
		{"set -g prefix C-a\r\n", "ctrl+a"},
		{"set -g prefix C-a\n", "ctrl+a"},
		{"set -g prefix C-a\nset-option -g prefix 'C-Space'\r\n", "ctrl+space"},
		{"set -g prefix C-a\nset -g prefix C-b\r\n", ""},
		{"set -g prefix C-abc\r\n", ""},
	} {
		if err := os.WriteFile(path, []byte(tc.input), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := tmuxPrefix(path); got != tc.want {
			t.Errorf("The prefix in %q gave %q. Expected %q.", tc.input, got, tc.want)
		}
	}
}
