package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestIntegrationInstallRovoWritesNothing: tuios reads Rovo CLI's hooks but
// does not write them, since Rovo rewrites ~/.rovo/config.yml itself. install
// rovo says where to find the hook to add and leaves the file alone, where
// install claude-code in the same home writes its settings.
func TestIntegrationInstallRovoWritesNothing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	for _, dir := range []string{".rovo", ".claude"} {
		if err := os.MkdirAll(filepath.Join(home, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	rovoConfig := filepath.Join(home, ".rovo", "config.yml")
	const before = "version: 1\neventHooks:\n  logFile: ~/.rovo/event_hooks.log\n  events: []\n"
	if err := os.WriteFile(rovoConfig, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	install := func(harness string) error {
		root := newRootCommand()
		root.SetArgs([]string{"integration", "install", harness})
		root.SilenceErrors, root.SilenceUsage = true, true
		return root.Execute()
	}

	err := install("rovo")
	if err == nil || !strings.Contains(err.Error(), "does not write them") || !strings.Contains(err.Error(), "agent-hook --help") {
		t.Fatalf("install rovo = %v, want it to say tuios does not write Rovo's hooks", err)
	}
	if got, _ := os.ReadFile(rovoConfig); string(got) != before {
		t.Fatalf("install rovo changed config.yml:\n%s", got)
	}

	if err := install("claude-code"); err != nil {
		t.Fatalf("install claude-code: %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(home, ".claude", "settings.json")); !strings.Contains(string(got), "agent-hook claude-code") {
		t.Fatalf("install claude-code wrote no hook:\n%s", got)
	}
}
