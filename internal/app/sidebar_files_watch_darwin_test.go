package app

import (
	"testing"
	"time"
)

func TestAttachDefersTheFirstDirectoryWatch(t *testing.T) {
	first, last := t.TempDir(), t.TempDir()
	m := &OS{Client: ClientLocal, IsDaemonSession: true, startedAt: time.Now()}
	defer m.stopFileWatch()
	m.filesView.Dir = first
	m.syncFileWatch()
	m.filesView.Dir = last
	m.syncFileWatch()
	select {
	case <-m.fileWatch.ch:
		if time.Since(m.startedAt) < fileWatchSettle {
			t.Fatal("The directory watch started during attach.")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("The directory watch did not request a fresh listing.")
	}
	m.fileWatch.mu.Lock()
	defer m.fileWatch.mu.Unlock()
	if m.fileWatch.dir != last {
		t.Fatalf("Watched %q, want %q", m.fileWatch.dir, last)
	}
}
