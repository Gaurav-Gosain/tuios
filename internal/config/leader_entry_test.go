package config

import (
	"strings"
	"testing"
)

func TestProposedLeaderCannotDisplaceKeyedEntries(t *testing.T) {
	cfg := loadTOML(t, `[[actions]]
name = "another"
action = "new_window"
key = "f9"

[[keybindings.command]]
name = "clock"
key = "opt+f11"
command = "date"
`)
	for key, action := range map[string]string{"f9": "user:another", "alt+f11": "command:clock"} {
		if got := LeaderProblem(cfg, key); !strings.Contains(got, action) {
			t.Errorf("proposed %s: %q", key, got)
		}
		next := *cfg
		next.Keybindings.LeaderKey = key
		got := NewKeybindRegistry(&next).LeaderClashes()
		if len(got) != 1 || got[0].Action != action {
			t.Errorf("leader %s: %v", key, got)
		}
	}
}
