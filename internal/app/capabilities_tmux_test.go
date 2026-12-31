package app

import (
	"strings"
	"testing"
	"time"
)

func TestProbePreservesTmuxPaneTitle(t *testing.T) {
	for _, tc := range []struct {
		term, tmux string
		direct     bool
	}{
		{"screen", "/tmp/example,123,0", false},
		{"tmux-256color", "/tmp/example,123,0", false},
		{"screen-256color", "", true},
		{"xterm-kitty", "", true},
	} {
		t.Setenv("TMUX", tc.tmux)
		caps := &HostCapabilities{Term: tc.term}
		var out strings.Builder
		ProbeTerminal(caps, &out, func(time.Duration, func(string) bool) string { return "" })
		s := out.String()
		if strings.Contains(s, "\x1b_G") != tc.direct || caps.KittyLate != tc.direct {
			t.Errorf("TERM=%s: expected direct graphics queries %t, got startup %t and retry %t",
				tc.term, tc.direct, strings.Contains(s, "\x1b_G"), caps.KittyLate)
		}
		if !strings.Contains(s, "\x1b[16t") || !strings.HasSuffix(s, "\x1b[c") || !caps.DA1Late {
			t.Errorf("TERM=%s lost the size or device query", tc.term)
		}
	}
}
