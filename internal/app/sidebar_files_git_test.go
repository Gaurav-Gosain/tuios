package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

// TestRailGitWatchSkipsUnchangedUpdatesAndInvalidates verifies that repeated
// RailGitSyncCmd calls do not re-walk git watch dirs when dir, root, and file
// tree state are unchanged, and recompute when applyRailGit or tree state
// invalidates the snapshot.
func TestRailGitWatchSkipsUnchangedUpdatesAndInvalidates(t *testing.T) {
	m := shotOS(t)
	m.Client = ClientLocal
	m.Settings.SidebarFilesGitStatus = true
	m.Settings.SidebarFilesStyle = config.SidebarFilesTree

	repo := t.TempDir()
	gitDir := filepath.Join(repo, ".git")
	if err := os.MkdirAll(filepath.Join(gitDir, "refs", "heads"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gitDir, "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(repo, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	m.filesView.Dir = repo
	m.railGit.dir = repo
	m.railGit.root = repo

	cmd := m.RailGitSyncCmd(true)
	if cmd == nil {
		t.Fatal("first RailGitSyncCmd did not start git watch")
	}
	t.Cleanup(func() { m.stopRailGitWatch() })

	if err := os.RemoveAll(gitDir); err != nil {
		t.Fatal(err)
	}

	if again := m.RailGitSyncCmd(true); again != nil {
		t.Fatal("unchanged RailGitSyncCmd recomputed watch targets")
	}

	m.filesTree.dirs = map[string]*fileTreeDir{sub: {}}
	m.filesTree.gen++
	if afterTree := m.RailGitSyncCmd(true); afterTree == nil {
		t.Fatal("tree state change did not invalidate watch target snapshot")
	}

	if err := os.MkdirAll(filepath.Join(gitDir, "refs", "heads"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gitDir, "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if afterGit := m.applyRailGit(railGitMsg{seq: m.railGit.seq, dir: repo, root: repo}); afterGit == nil {
		t.Fatal("applyRailGit did not invalidate watch target snapshot")
	}
}
