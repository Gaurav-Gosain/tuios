package app

import (
	"strings"
	"testing"
)

func TestPaneLinkAcrossSchemeWrap(t *testing.T) {
	const target = "https://example.org/manual"
	for _, split := range []int{6, 7} {
		for _, gap := range []string{"", "\r\n"} {
			m, win := linkTestOS(t, "")
			m.Settings.LinkRules = nil
			pad := strings.Repeat(" ", win.Terminal.Width()-split)
			win.WriteOutput([]byte(pad + target[:split] + gap + target[split:]))
			win.MarkContentDirty()
			if gap == "" && !m.findsLinksIn(win.Terminal, win) {
				t.Fatalf("The pane skipped the link at %d.", split)
			}
			out := m.renderTerminal(win, true, false)
			if strings.Contains(out, target) != (gap == "") {
				t.Fatalf("Incorrect link at %d with a gap of %q.", split, gap)
			}
		}
	}
}
