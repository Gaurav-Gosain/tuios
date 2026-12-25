//go:build linux

package session

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// TestReviewATranscriptThatIsAPipeDoesNotBlock verifies that a named pipe at
// a transcript path is refused immediately rather than blocking on open.
func TestReviewATranscriptThatIsAPipeDoesNotBlock(t *testing.T) {
	path := filepath.Join(t.TempDir(), convA+".jsonl")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, _, err := conversationFile{path: path, harness: "claude-code", format: "claude-code-jsonl"}.read(func([]ReadAgentTurn) bool { return false })
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected error for named pipe transcript")
		}
	case <-time.After(3 * time.Second):
		if f, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			_ = f.Close()
		}
		t.Error("the read still waits after 3 s")
	}
}
