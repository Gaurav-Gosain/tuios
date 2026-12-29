package app

import (
	"encoding/json"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/review"
)

func TestReviewFilesPickedEntry(t *testing.T) {
	for _, name := range []string{"retry.go", ".changes"} {
		t.Run(name, func(t *testing.T) {
			m, f := reviewOS(t)
			f.diff["worktree"] = "/work"
			f.diff["files"].([]review.File)[0].Path = "api/" + name
			load := m.openReviewOn("build", "api-2", "w-1", "agent")
			m.applyReviewDiff(load().(ReviewDiffMsg))
			m.transfers.call = func(verb string, p map[string]any, _ time.Duration) (json.RawMessage, error) {
				if verb != "file-list" || p["host"] != "build" || p["dir"] != "/work/api" {
					t.Fatalf("Wrong listing: %s %v", verb, p)
				}
				return json.RawMessage(`{"dir":"/work/api","entries":[{"name":".changes"},{"name":"first.go"},{"name":"retry.go"}]}`), nil
			}
			batch := m.ReviewShowInFiles()().(tea.BatchMsg)
			m.HandleFilesList(batch[0]().(filesListMsg))
			target, ok := m.filesLookTarget()
			if !ok || target.host != "build" || target.path != "/work/api/"+name {
				t.Fatalf("Wanted build /work/api/%s. Preview selected %q %q.", name, target.host, target.path)
			}
			if m.explorer.hidden || m.filesCur().hidden != (name == ".changes") {
				t.Fatal("Review changed the hidden file preference.")
			}
		})
	}
}
