package harness

import (
	"strings"
	"testing"
)

func TestCodexRecapAboveComposer(t *testing.T) {
	r := testRegistry(t)
	const banner = "  Your 2026 Codex Recap\n› 1. Watch now\n  2. Don’t ask again for 2026\n  ↑↓ choose · enter select · esc dismiss · type to continue\n"
	const empty = "› Ask Codex to do anything\n  ? for shortcuts"
	for _, tc := range []struct {
		name, screen string
		ready        bool
	}{
		{"offer", banner + empty, true},
		{"later year", strings.ReplaceAll(banner, "2026", "2031") + empty, true},
		{"different years", strings.Replace(banner, "2026", "2031", 1) + empty, false},
		{"draft", banner + "› my draft\n  ? for shortcuts", false},
		{"approval", strings.Replace(banner, "Watch now", "Allow this command", 1) + empty, false},
		{"other menu", "› 1. Yes\n  2. No\n" + banner + empty, false},
		{"no composer", banner, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows, shown := splitBoxScreen(tc.screen, "Ask Codex to do anything")
			state, _, _ := r.Classify("codex", rows)
			box := r.ReadMailBox("codex", rows, shown, 0)
			if ready := state == "idle" && box.Known && !box.Draft && !box.Form; ready != tc.ready {
				t.Errorf("state %q, box %+v, want ready %v", state, box, tc.ready)
			}
		})
	}
}
