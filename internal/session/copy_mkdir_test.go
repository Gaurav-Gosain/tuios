package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCopyCreatesMissingFolderOnHost(t *testing.T) {
	hub, _ := startHubAndFar(t)
	waitForHostUp(t, hub, "build")
	dir := t.TempDir()
	src := filepath.Join(dir, "notes")
	if err := os.WriteFile(src, []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, place := range []string{"into", "auto"} {
		t.Run(place, func(t *testing.T) {
			folder := filepath.Join(dir, place, "missing")
			target := folder + "/"
			final := filepath.Join(folder, "notes")
			if place == "auto" {
				target = filepath.Join(folder, "renamed")
				final = target
			}
			params := map[string]any{"src": Endpoint{Path: src}, "dst": Endpoint{Host: "build", Path: target}, "place": place}
			for _, create := range []bool{false, true} {
				if create {
					params["mkdir"] = true
				}
				out, err := hub.verbTransferStart(&connState{}, mustJSON(params))
				if err != nil {
					t.Fatal(err)
				}
				job := hub.transfers.get(out.(TransferRow).ID)
				eventually(t, "copy ends", 5*time.Second, func() bool { return transferEnded(job.getState()) })
				row := job.row()
				if !create {
					if row.Code != ErrVerbNoFile || !strings.Contains(row.Error, folder) || !strings.Contains(row.Error, "--mkdir") {
						t.Errorf("missing folder: %s %s", row.Code, row.Error)
					}
					if _, err := os.Stat(folder); !os.IsNotExist(err) {
						t.Fatal("created the folder without --mkdir")
					}
				} else if data, err := os.ReadFile(final); err != nil || string(data) != "hello" || row.State != transferDone {
					t.Errorf("copy: %s %s, file: %q, %v", row.State, row.Error, data, err)
				}
			}
		})
	}
}
