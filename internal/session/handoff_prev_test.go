package session

import (
	"os"
	"path/filepath"
	"testing"
)

// TestKeepingTheRunningBinaryLeavesItUnchanged: the copy that a daemon keeps
// for a fallback changes nothing on the binary itself. Two daemons can run one
// binary, and a hard link changes its change time, so the other daemon read
// the binary as replaced and refused its upgrade.
func TestKeepingTheRunningBinaryLeavesItUnchanged(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		t.Fatal(err)
	}
	before, err := statFileID(exe)
	if err != nil {
		t.Fatal(err)
	}
	prev, err := keepRunningBinary(filepath.Join(filepath.Dir(exe), "kept"))
	if err != nil {
		t.Fatal(err)
	}
	if prev.open != nil {
		defer func() { _ = prev.open.Close() }()
	}
	after, err := statFileID(exe)
	if err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Errorf("the binary reads as replaced: %+v, before %+v", after, before)
	}
}
