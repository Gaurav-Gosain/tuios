package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPreviewFollowsSaves(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "notes.md")
	write := func(p, text string) {
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(path, "# Draft")
	for _, replace := range []bool{false, true} {
		changed := make(chan struct{})
		watchPreview(t.Context(), path, func() { close(changed) })
		if replace {
			tmp := filepath.Join(dir, "saved")
			write(tmp, "# Draft")
			if err := os.Rename(tmp, path); err != nil {
				t.Fatal(err)
			}
		} else {
			write(path, "# Ready")
		}
		select {
		case <-changed:
		case <-time.After(2 * time.Second):
			t.Fatalf("no change event with replacement %v", replace)
		}
	}
}
