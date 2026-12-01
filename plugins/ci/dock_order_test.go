package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestAnOlderFocusRunDoesNothing: tuios starts the dock run of each focus at
// once, so the run of a focus can take the dock lock after the run of the
// focus that came after it. That older run must not touch the cell or
// focus.json. TestPluginCIDock lost the cell, and the message at the end of
// the build, when a focus on a pane outside any checkout was handled last.
func TestAnOlderFocusRunDoesNothing(t *testing.T) {
	t.Setenv("TUIOS_PLUGIN_STATE_DIR", t.TempDir())
	for _, step := range []struct {
		seq  string
		want bool
	}{
		{"2", true},
		{"1", false},
		{"2", false},
		{"3", true},
		{"", true},
		{"junk", true},
	} {
		t.Setenv("TUIOS_PLUGIN_EVENT_SEQ", step.seq)
		if got := newestFocus(); got != step.want {
			t.Fatalf("the run of event %q: newest = %v, want %v", step.seq, got, step.want)
		}
	}
	b, err := os.ReadFile(filepath.Join(stateDir(), "dock-seq"))
	if err != nil || string(b) != "3\n" {
		t.Fatalf("dock-seq holds %q (%v), want the newest event, 3", b, err)
	}
}
