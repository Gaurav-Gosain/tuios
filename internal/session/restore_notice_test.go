package session

import (
	"strings"
	"testing"
)

func TestFirstLaunchNotice(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	var out strings.Builder
	if n := ReportBeforeStart(&out, ""); n != 0 {
		t.Fatalf("found %d saved sessions", n)
	}
	for _, phrase := range []string{"No saved sessions to restore", "daemon", "new session"} {
		if !strings.Contains(out.String(), phrase) {
			t.Errorf("%q lacks %q", out.String(), phrase)
		}
	}
}
