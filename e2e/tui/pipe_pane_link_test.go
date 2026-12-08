package tuie2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestPipePaneCommandOverALinkNeedsOpen: the command form of pipe-pane starts
// /bin/sh -c on the far machine, so a link must allow open for it. A link
// that allows only list and files gets a refusal, and nothing runs. With open
// allowed, the same call runs the command.
func TestPipePaneCommandOverALinkNeedsOpen(t *testing.T) {
	run := func(t *testing.T, policy string) (string, error) {
		base := t.TempDir()
		remote := remoteMachine(t)
		writeRemoteConfig(t, remote, policy)
		hubWithFileHost(t, base, remote, writeFakeSSHTo(t, base, remote))
		far := dialHostVerbs(t, base)
		marker := filepath.Join(xdgDir(remote, "HOME"), "pipe-pane-ran")
		_, err := far.call("pipe-pane", map[string]any{"session": "far", "command": "touch " + marker})
		return marker, err
	}

	t.Run("list and files only", func(t *testing.T) {
		marker, err := run(t, listFilesPolicy)
		if err == nil || !strings.Contains(err.Error(), "refused") {
			t.Fatalf("pipe-pane with a command over a list and files link: want a refusal, got %v", err)
		}
		if _, serr := os.Stat(marker); serr == nil {
			t.Fatalf("the refused pipe-pane still ran its command: %s exists", marker)
		}
	})

	t.Run("open allowed", func(t *testing.T) {
		marker, err := run(t, "[hosts.\"*\"]\nallow = [\"list\", \"files\", \"open\"]\n")
		if err != nil {
			t.Fatalf("pipe-pane with a command over a link that allows open: %v", err)
		}
		waitUntil(t, "the command of pipe-pane runs on the far machine", 10*time.Second, func() (bool, string) {
			_, serr := os.Stat(marker)
			return serr == nil, marker + " is missing"
		})
	})
}
