//go:build !windows && !js

package main

import (
	"os"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/xpty"
)

func TestSessionListWrapsKeycap(t *testing.T) {
	for _, width := range []int{60, 78, 80, 200} {
		prefix := strings.Repeat("a", width-1)
		const tail = "1\ufe0f\u20e3fgh"
		rows := [][]string{{prefix + tail, "1", "detached", "-", "-"}}
		got := ansi.Strip(renderSessionTable(rows, width))
		if !strings.HasPrefix(got, prefix+"\n"+tail+"\n") {
			t.Errorf("at %d columns the keycap must start the second row: %q", width, got)
		}
	}
}

func TestSessionListFitsTheTerminal(t *testing.T) {
	p, err := xpty.NewUnixPty(40, 12)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	stdout := os.Stdout
	defer func() { os.Stdout = stdout }()
	os.Stdout = p.Slave()

	groups := map[string][][]string{"": {
		{"api logs east", "1", "detached", "1 day ago", "just now"},
		{"api logs west", "2", "attached", "1 hour ago", "just now"},
	}}
	check := func(width int) string {
		t.Helper()
		if err := p.Resize(width, 12); err != nil {
			t.Fatal(err)
		}
		out := ansi.Strip(renderSpaceGroups(groups))
		for line := range strings.SplitSeq(out, "\n") {
			if w := ansi.StringWidth(line); w > width {
				t.Errorf("a line uses %d cells in a %d-column terminal: %q", w, width, line)
				break
			}
		}
		return out
	}
	for _, width := range []int{40, 50, 80} {
		lines := tableLines(check(width))
		if len(lines) != 6 {
			t.Fatalf("expected six lines at %d columns, got %v", width, lines)
		}
		for i, row := range groups[""] {
			for _, cell := range row[:3] {
				if !strings.Contains(lines[i+3], cell) {
					t.Errorf("missing %q from %q", cell, lines[i+3])
				}
			}
		}
		if width == 80 && !strings.Contains(lines[1], "LAST ACTIVE") {
			t.Error("the wide table lost the activity column")
		}
	}
	groups["support"] = [][]string{{"production logs 東京 west", "1 pane + 3 scratch", "restored", "-", "just now"}}
	out := check(40)
	for _, text := range []string{"support", "production logs 東京 west", "1 pane + 3 scratch", "restored", "api logs east"} {
		if !strings.Contains(out, text) {
			t.Errorf("missing %q from the grouped list:\n%s", text, out)
		}
	}
}
