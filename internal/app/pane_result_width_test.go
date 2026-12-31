package app

import (
	"strings"
	"testing"
)

func TestResultKeepsWholeExitCode(t *testing.T) {
	w := newTestWindow(t, "window-1", 64, 10)
	m := newTestOS(w)
	w.ResultSummary = "Exit 127 · 85 ms · 6 B"
	for width := 5; width <= 18; width++ {
		title := windowTitleText(w, "", 1, width, &m.Settings)
		if !strings.Contains(title, "127") {
			t.Errorf("Width %d showed %q", width, title)
		}
	}
}
