package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/sessiontree"
)

func TestProjectsUseTheAttachedMachineWorktree(t *testing.T) {
	m := sidebarTestOS(t, 140, 40, "left")
	m.Settings.SidebarSections = "sessions,projects,terminals"
	tree := sessiontree.Build([]sessiontree.SessionInput{{
		Name: "work", IsCurrent: true, Worktree: &sessiontree.WorktreeRef{RepoRoot: "/srv/remote"},
		Windows: []sessiontree.WindowInput{{ID: "w1", Cwd: "/shared/app"}, {ID: "w2", Cwd: "/only-there"}},
	}})
	m.ApplyProjectRepos(ProjectReposMsg{Repos: map[string]string{"/shared/app": "/shared/local"}})
	m.AttachedHost = "build"
	rows := m.sidebarProjectRows(tree.Sessions)
	if len(rows) != 3 || rows[0].Title != "remote" || rows[0].Key != "build\x00/srv/remote" || rows[0].Count != 2 {
		t.Fatalf("The linked project has the wrong rows. Got %+v.", rows)
	}
	if m.ProjectsSyncCmd() != nil {
		t.Fatal("A folder on the linked machine triggered a local lookup.")
	}
	m.AttachedHost = ""
	rows = m.sidebarProjectRows(tree.Sessions)
	if len(rows) != 2 || rows[0].Title != "local" || rows[1].Pane.WindowID != "w1" {
		t.Fatalf("The local folder lost its project. Got %+v.", rows)
	}
}
