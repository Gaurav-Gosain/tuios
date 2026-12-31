package main

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestRenderTable(t *testing.T) {
	got := ansi.Strip(renderTable(
		[]string{"NAME", "STATE"},
		[][]string{
			{"alpha", "running"},
			{"beta-long", "ok"},
		},
		tableColumns(0, 1),
	))
	lines := strings.Split(got, "\n")
	if len(lines) != 6 {
		t.Fatalf("got %d lines, want 6:\n%s", len(lines), got)
	}
	w0 := lipgloss.Width(lines[0])
	for i, ln := range lines {
		if w := lipgloss.Width(ln); w != w0 {
			t.Fatalf("line %d width = %d, want %d:\n%s", i, w, w0, got)
		}
	}
	if !strings.HasPrefix(lines[0], "╭") || !strings.HasSuffix(lines[0], "╮") {
		t.Fatalf("bad top border: %q", lines[0])
	}
	if !strings.HasPrefix(lines[2], "├") || !strings.HasSuffix(lines[2], "┤") {
		t.Fatalf("bad header separator: %q", lines[2])
	}
	if !strings.HasPrefix(lines[5], "╰") || !strings.HasSuffix(lines[5], "╯") {
		t.Fatalf("bad bottom border: %q", lines[5])
	}
	if !strings.Contains(lines[1], "NAME") || !strings.Contains(lines[3], "alpha") || !strings.Contains(lines[4], "beta-long") {
		t.Fatalf("missing table content:\n%s", got)
	}
}
