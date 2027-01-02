package session

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

// The check finds the lock among many open files, in the first batch of
// names and in a later one, and says no when the file is open without a lock.
func TestHoldsFileLockAmongManyFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.lock")
	open := func() *os.File {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = f.Close() })
		return f
	}
	first := open()
	for range 3 * fdBatch {
		f, err := os.Open(os.DevNull)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = f.Close() })
	}
	last := open()
	if int(last.Fd()) < 3*fdBatch {
		t.Fatalf("the last file is %d, want it past the first batches", last.Fd())
	}
	if holdsFileLock(os.Getpid(), path) {
		t.Fatal("no lock is held, and the check says it is")
	}
	for _, f := range []*os.File{first, last} {
		if err := unix.Flock(int(f.Fd()), unix.LOCK_EX); err != nil {
			t.Fatal(err)
		}
		if !holdsFileLock(os.Getpid(), path) {
			t.Fatalf("file %d holds the lock, and the check says no", f.Fd())
		}
		if err := unix.Flock(int(f.Fd()), unix.LOCK_UN); err != nil {
			t.Fatal(err)
		}
	}
	if holdsFileLock(os.Getpid(), path+".none") || holdsFileLock(1<<30, path) {
		t.Fatal("a missing file or process holds a lock")
	}
}
