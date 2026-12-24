package config

import (
	"testing"
	"time"

	"github.com/pelletier/go-toml/v2"
)

func TestSidebarDoneHold(t *testing.T) {
	if DefaultConfig().Appearance.Sidebar.DoneHold != "off" || DefaultSettings().SidebarDoneHold != 0 {
		t.Fatal("done_hold should be disabled by default")
	}
	for _, tc := range []struct {
		value string
		want  time.Duration
		warn  bool
	}{
		{"off", 0, false},
		{"0", 0, false},
		{"1h", time.Hour, false},
		{"1m500ms", time.Minute + 500*time.Millisecond, false},
		{"bad", 0, true},
		{"-1m", 0, true},
		{"0s", 0, false},
	} {
		t.Run(tc.value, func(t *testing.T) {
			cfg := DefaultConfig()
			if err := toml.Unmarshal([]byte(`appearance.sidebar.done_hold = "`+tc.value+`"`), cfg); err != nil {
				t.Fatal(err)
			}
			s := DefaultSettings()
			s.SidebarDoneHold = time.Second
			ApplyAppearanceConfig(cfg, &s)
			if s.SidebarDoneHold != tc.want {
				t.Errorf("hold = %v, want %v", s.SidebarDoneHold, tc.want)
			}
			warned := false
			for _, w := range ValidateConfig(cfg).Warnings {
				if w.Field == "appearance.sidebar" && w.Key == "done_hold" {
					warned = true
				}
			}
			if warned != tc.warn {
				t.Errorf("warning = %v, want %v", warned, tc.warn)
			}
		})
	}
}
