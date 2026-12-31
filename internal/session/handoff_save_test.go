package session

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
)

func TestUpgradeDoesNotRequireOptionalFiles(t *testing.T) {
	d := NewDaemon(&DaemonConfig{})
	d.attention.path = "attention"
	d.reviewNotes.path = "notes"
	var writes atomic.Int32
	for _, file := range []*fileSaver{&d.attention.file, &d.reviewNotes.file} {
		file.write = func(string, []byte) error { writes.Add(1); return errors.New("disk full") }
	}
	if !d.prepareSavedState() || writes.Load() != 0 {
		t.Errorf("clean upgrade attempted %d writes", writes.Load())
	}
	writes.Store(0)
	d.attention.mu.Lock()
	d.attention.changedLocked()
	d.attention.mu.Unlock()
	d.reviewNotes.mu.Lock()
	d.reviewNotes.changedLocked()
	d.reviewNotes.mu.Unlock()
	for range 2 {
		if !d.prepareSavedState() {
			t.Error("optional save failure blocked upgrade")
		}
	}
	d.attention.file.wait()
	d.reviewNotes.file.wait()
	if got := writes.Load(); got != 2 {
		t.Errorf("got %d writes, want one per dirty store", got)
	}
}

func TestUpgradeCarriesUnsavedItemsAndNotes(t *testing.T) {
	d := NewDaemon(&DaemonConfig{})
	root := t.TempDir()
	d.attention.path = filepath.Join(root, "items.json")
	d.reviewNotes.path = filepath.Join(root, "notes.json")
	for _, file := range []*fileSaver{&d.attention.file, &d.reviewNotes.file} {
		file.write = func(string, []byte) error { return errors.New("read only") }
	}
	d.attention.noteSessionEvent("work", agentEvent("w1", "working", "errored", "", "boom", 0, 0))
	d.reviewNotes.setBase(root, "w1", "origin/main")
	if !d.prepareSavedState() {
		t.Fatal("failed to prepare upgrade")
	}
	var state handoffDaemon
	d.capturePendingStores(&state)
	if len(state.Attention) == 0 || len(state.ReviewNotes) == 0 {
		t.Fatal("missing unsaved stores")
	}
	a, _ := recordingAttention()
	a.loadKeeping(d.attention.path, func(string, string) bool { return true }, nil, state.Attention)
	var notes reviewNoteStore
	notes.loadSaved(d.reviewNotes.path, func(string) bool { return true }, state.ReviewNotes)
	a.submit(true)
	notes.submit(true)
	a.file.wait()
	notes.file.wait()
	if items := openItems(t, a); len(items) != 1 || items[0].Window != "w1" {
		t.Fatalf("lost attention item: %v", items)
	}
	if _, base := notes.list(root, "w1"); base != "origin/main" {
		t.Fatal("lost review base")
	}
}

func TestUpgradeDiskFull(t *testing.T) {
	err := upgradeRefusal(&os.PathError{Op: "open", Path: "manifest", Err: syscall.ENOSPC})
	if err.Code != ErrVerbDiskFull || !strings.Contains(err.Message, "still running") {
		t.Fatalf("want a disk full error that explains the outcome, got %v", err)
	}
}
