package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestProjectsRefreshWhenARepositoryAppears(t *testing.T) {
	dir := t.TempDir()
	now := time.Unix(1000, 0)
	m := &OS{clock: func() time.Time { return now }}
	m.ApplyProjectRepos(ProjectReposMsg{Repos: map[string]string{dir: ""}})
	if m.projectRepoOf(dir) != "" || m.ProjectsSyncCmd() != nil {
		t.Fatal("The same folder triggered another read immediately.")
	}
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := m.projects.gen
	now = now.Add(time.Minute)
	m.ProjectsSyncCmd()
	if m.projects.gen == before {
		t.Fatal("The sidebar kept its old rows.")
	}
	m.projectRepoOf(dir)
	read := m.ProjectsSyncCmd()
	if read == nil {
		t.Fatal("Projects did not check the folder again.")
	}
	m.ApplyProjectRepos(read().(ProjectReposMsg))
	if got := m.projectRepoOf(dir); got != dir {
		t.Fatalf("Projects found %q instead of %q.", got, dir)
	}
	now = now.Add(time.Minute)
	m.ProjectsSyncCmd()
	if got := m.projectRepoOf(dir); got != dir || m.ProjectsSyncCmd() == nil {
		t.Fatal("Keep the previous project visible during the next read.")
	}
}
