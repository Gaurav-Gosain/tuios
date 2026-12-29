package app

import (
	"encoding/json"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func TestReviewFilesListsReviewedMachine(t *testing.T) {
	for _, host := range []string{"build", ""} {
		m, f := reviewOS(t)
		f.diff["worktree"] = "/work"
		load := m.openReviewOn(host, "api-2", "w-1", "agent")
		m.applyReviewDiff(load().(ReviewDiffMsg))
		read := false
		m.transfers.call = func(verb string, params map[string]any, _ time.Duration) (json.RawMessage, error) {
			if verb != "file-list" || params["host"] != host || params["dir"] != "/work/api" {
				t.Fatalf("Unexpected listing for host %q. Got %s %v.", host, verb, params)
			}
			read = true
			return json.RawMessage("{}"), nil
		}
		cmd := m.ReviewShowInFiles()
		if cmd == nil || !m.FilesViewOpen() || m.ReviewOpen() || m.filesCur().host != host || m.filesCur().pick != "retry.go" {
			t.Fatalf("Files lost the selection on host %q.", host)
		}
		batch := cmd().(tea.BatchMsg)
		batch[0]()
		if !read {
			t.Fatal("Files did not request the folder.")
		}
	}
	m, f := reviewOS(t)
	f.diff["worktree"] = "/work"
	load := m.openReviewOn("build", "api-2", "w-1", "agent")
	m.applyReviewDiff(load().(ReviewDiffMsg))
	m.DaemonClient = nil
	m.transfers.call = nil
	if m.ReviewShowInFiles() != nil || !m.ReviewOpen() || m.FilesViewOpen() {
		t.Fatal("Review opened a local folder without a link.")
	}
}
