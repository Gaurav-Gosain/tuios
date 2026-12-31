package app_test

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/apptest"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestHintsWorkspaceNotice(t *testing.T) {
	f := apptest.New(t, apptest.Workspaces(map[int]int{1: 1, 2: 1}))
	f.Push(func(s *session.SessionState) { s.CurrentWorkspace = 2; s.FocusedWindowID = s.Windows[1].ID })
	if !strings.Contains(f.Text(), "Switched to workspace 2") {
		t.Fatal(f.Text())
	}
	f.Keys("alt+1")
	if !strings.Contains(f.Text(), "Switched to workspace 1") {
		t.Fatal(f.Text())
	}
	f.Push(func(s *session.SessionState) { s.CurrentWorkspace = 2; s.FocusedWindowID = s.Windows[1].ID })
	if len(f.M.Notifications) != 1 || !strings.Contains(f.Text(), "Switched to workspace 2") {
		t.Fatal(f.M.Notifications)
	}
}
