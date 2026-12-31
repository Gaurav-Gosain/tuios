package app

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestSlowCommandToastKeepsTheExitStatus(t *testing.T) {
	for _, tc := range []struct {
		cmd        string
		code       int
		kind, tail string
	}{
		{strings.Repeat("x", 160), 7, "warning", ", exit 7"},
		{"echo finished in " + strings.Repeat("界", 48), 12, "warning", ", exit 12"},
		{"echo failed after a retry", 0, "success", " finished in "},
	} {
		m := newNarrowOS(t, 120, 40)
		s := session.SlowCommandText(tc.cmd, 16000, &tc.code)
		if len(s) > 160 || !utf8.ValidString(s) || !strings.Contains(s, tc.tail) {
			t.Errorf("The summary lost the status or exceeds the byte limit. Got %q.", s)
		}
		m.slowCommandToast(session.AttentionItem{Summary: s, Window: "other", Session: "test"})
		if n := len(m.Notifications); n == 0 || m.Notifications[n-1].Type != tc.kind {
			t.Errorf("The notification for %q needs type %q.", s, tc.kind)
		}
	}
}
