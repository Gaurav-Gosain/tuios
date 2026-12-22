package session

import (
	"os"
	"path/filepath"
	"testing"
)

// TestTheKernelNamesTheHolderOfTheLock: a process that has the lock file open is
// not the daemon. The one that holds the lock is, also with no record of it.
func TestTheKernelNamesTheHolderOfTheLock(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "tuios.sock")
	open, err := os.OpenFile(startLockPath(sock), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = open.Close() }()
	if ProvedDaemon(sock, os.Getpid()) {
		t.Error("a process that only has the lock file open counts as the daemon")
	}
	lock, err := acquireStartLock(sock)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Close() }()
	if !ProvedDaemon(sock, os.Getpid()) {
		t.Error("the process that holds the lock does not count as the daemon")
	}
}
