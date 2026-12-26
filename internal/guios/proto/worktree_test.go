package proto

import "testing"

func TestWorktreeDirOfHostedPane(t *testing.T) {
	s := Session{Focus: "far", Panes: []Pane{{ID: "near", Dir: "project"}, {ID: "far", Host: "other", Dir: "project"}}}
	if s.WorktreeDir() != "" {
		t.Fatal("a hosted pane supplied a local worktree folder")
	}
	s.Focus = "near"
	if s.WorktreeDir() != "project" {
		t.Fatal("the selected local pane lost its worktree folder")
	}
	s.Pane, s.Panes = s.Panes[1], nil
	if s.WorktreeDir() != "" {
		t.Fatal("the fallback used a folder on another host")
	}
}
